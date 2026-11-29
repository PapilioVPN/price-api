//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/catalog"
	"github.com/PapilioVPN/price-api/internal/modules/pricing"
	calculatorstore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	engineruns "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/httpapi/runs"
	enginequeue "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/asynq"
	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/sources"
	redisstore "github.com/PapilioVPN/price-api/internal/platform/redis"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

const key = "engine-native-http-test-key"

type runtime struct {
	ctx            context.Context
	router         chi.Router
	pool           *pgxpool.Pool
	queries        *testutil.QueryCounter
	cacheCounter   *testutil.RedisCounter
	store          enginestore.Repository
	configurations *enginestore.ConfigurationCache
	queue          *asynq.Client
	mux            *asynq.ServeMux
	inspector      *asynq.Inspector
	options        asynq.RedisConnOpt
	config         settings.EngineConfig
	stop           func(context.Context) error
	remoteURL      string
	prefix, symbol string
	ids            []int64
	providerID     int64
	calls          atomic.Int64
}

func newRuntime(t *testing.T, size int, handler http.HandlerFunc) *runtime {
	t.Helper()
	return newScheduledRuntime(t, size, handler, time.Hour)
}

func newScheduledRuntime(t *testing.T, size int, handler http.HandlerFunc, heartbeatInterval time.Duration) *runtime {
	t.Helper()
	ctx, pool, queries := testutil.Postgres(t)
	_, cache, counter := testutil.Redis(t)
	options, err := asynq.ParseRedisURI(os.Getenv("TEST_PRICE_JOBS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	jobsRedis, err := redisstore.Open(os.Getenv("TEST_PRICE_JOBS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = jobsRedis.Close() })
	queue := asynq.NewClient(options)
	inspector := asynq.NewInspector(options)
	queueName := "test-engine-" + uuid.NewString()
	t.Cleanup(func() {
		if err := inspector.DeleteQueue(queueName, true); err != nil && !errors.Is(err, asynq.ErrQueueNotFound) {
			t.Errorf("cleanup engine queue: %v", err)
		}
		_ = inspector.Close()
		_ = queue.Close()
	})
	f := &runtime{ctx: ctx, pool: pool, queries: queries, cacheCounter: counter, store: enginestore.Repository{Client: cache}, queue: queue,
		mux: asynq.NewServeMux(), inspector: inspector, options: options, prefix: uuid.NewString(),
		config: settings.EngineConfig{ConfigurationCacheTTL: 30 * time.Second, Queue: queueName, Timeout: 5 * time.Second, Retention: time.Hour, MaxResponseBytes: 4096}}
	f.symbol = f.prefix + "S"
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if pool.Stat().AcquiredConns() != 0 {
			t.Error("worker retained SQL connection during HTTP")
		}
		f.calls.Add(1)
		handler(w, r)
	}))
	t.Cleanup(remote.Close)
	f.remoteURL = remote.URL
	httpClient := remote.Client()
	t.Cleanup(httpClient.CloseIdleConnections)
	var router chi.Router
	app := fx.New(fx.NopLogger, fx.Supply(settings.BridgeConfig{}),
		fx.Supply(fx.Annotate(jobsRedis, fx.ResultTags(`name:"jobs"`))),
		fx.Supply(pool, cache, queue, f.mux, httpClient, f.config,
			settings.CalculatorConfig{ConfigurationCacheTTL: 30 * time.Second, Queue: queueName, Timeout: time.Second, Retention: time.Hour},
			settings.ChartsConfig{History: settings.ChartHistoryConfig{MinuteKeep: 30 * 24 * time.Hour, HourKeep: 365 * 24 * time.Hour, CompactionInterval: time.Hour}, MaxReadCandles: 100000, BatchSize: 5000, Interval: time.Minute, FlushInterval: time.Hour, Queue: queueName, Timeout: time.Second, Retention: time.Hour},
			settings.BubblesConfig{Queue: queueName, Timeout: time.Second, Retention: time.Hour},
			settings.LoginConfig{Queue: queueName, Timeout: time.Second, Retention: time.Hour, MaxResponseBytes: 4096},
			settings.HTTPConfig{MaxBodyBytes: 4096, MaxBatchSize: 100, RequestTimeout: time.Second}, settings.AuthConfig{Key: key, PricingScope: "engine-pricing"}),
		fx.Provide(func() chi.Router { return chi.NewRouter() }), pricing.Module, sources.Module, catalog.Module,
		fx.Decorate(func(schedule *enginequeue.Schedule) *enginequeue.Schedule {
			schedule.Scheduler = asynq.NewSchedulerFromRedisClient(jobsRedis, &asynq.SchedulerOpts{HeartbeatInterval: heartbeatInterval})
			return schedule
		}),
		fx.Decorate(func(store *enginestore.ConfigurationCache) *enginestore.ConfigurationCache {
			store.Key = f.prefix + ":configuration"
			return store
		}), fx.Decorate(func(store *calculatorstore.ConfigurationCache) *calculatorstore.ConfigurationCache {
			store.Key = f.prefix + ":calculator-configuration"
			t.Cleanup(func() { _ = cache.Del(context.Background(), store.Key).Err() })
			return store
		}), fx.Populate(&router, &f.configurations))
	if err := app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Stop(context.Background()); err != nil {
			t.Errorf("stop engine module: %v", err)
		}
	})
	f.router = router
	f.stop = app.Stop
	request := httpconfig.Request{Method: "GET", URL: remote.URL, Timeout: 3 * time.Second, Headers: http.Header{"Authorization": {"Bearer {{.Credentials.token}}"}}}
	rows, err := pool.Query(ctx, `WITH g AS (
 INSERT INTO source_groups(title,code) VALUES('Group',$2 || 'G') RETURNING id
 ),p AS (
 INSERT INTO providers(group_id,title,code,credentials) SELECT id,'Provider',$2 || 'P','{"token":"ready"}'::jsonb FROM g RETURNING id
 ),a AS (
 INSERT INTO assets(title,code) VALUES('Gold',$2 || 'A') RETURNING id
 ),s AS (
 INSERT INTO symbols(asset_id,title,code,currency) SELECT id,'Gold',$2 || 'S','rial' FROM a RETURNING id
 ),f AS (
 INSERT INTO fetchers(provider_id,title,code,request,poll_interval_ns)
 SELECT p.id,'Request',$2 || 'F' || lpad(n::text,3,'0'),
 $1::jsonb || jsonb_build_object('Query',jsonb_build_object('index',jsonb_build_array(n::text))),5000000000
 FROM p CROSS JOIN generate_series(0,$3::int-1) AS n RETURNING id,provider_id,code
 ),e AS (
 INSERT INTO extractors(fetcher_id,symbol_id,title,code,format,fields)
 SELECT f.id,s.id,'Quote',replace(f.code,'F','E'),'json','{"Price":{"Path":"$.price","OnMissing":"error"}}'::jsonb FROM f CROSS JOIN s
 ) SELECT id,provider_id FROM f ORDER BY id`, request, f.prefix, size)
	if err != nil {
		t.Fatal(err)
	}
	f.ids, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (int64, error) {
		var id int64
		err := row.Scan(&id, &f.providerID)
		return id, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO pricing_settings(id,engine_enabled,engine_interval_ns,max_concurrent_fetches) VALUES(1,false,5000000000,2)`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		keys := []string{f.configurations.Key, "pricing:engine:quotes:" + f.symbol}
		for i := range size {
			keys = append(keys, "pricing:engine:fetchers:"+f.code(i), "pricing:engine:extractors:"+f.extractor(i))
		}
		if err := cache.Del(cleanup, keys...).Err(); err != nil {
			t.Errorf("cleanup engine cache: %v", err)
		}
	})
	f.queries.Count.Store(0)
	f.cacheCounter.Reset()
	return f
}
func (f *runtime) code(i int) string      { return fmt.Sprintf("%sF%03d", f.prefix, i) }
func (f *runtime) extractor(i int) string { return fmt.Sprintf("%sE%03d", f.prefix, i) }

func token(t *testing.T, scope string, mask uint64) string {
	t.Helper()
	value, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "1", "aud": "admin", "type": "access", "jti": "engine-test",
		"iat": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(time.Minute).Unix(), "data": map[string]any{"scopes": map[string]uint64{scope: mask}}}).SignedString([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	return value
}
func request(t *testing.T, f *runtime, path, body string, mask uint64) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if mask != 0 {
		req.Header.Set("Authorization", "Bearer "+token(t, "engine-pricing", mask))
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	return w
}
func accepted(t *testing.T, w *httptest.ResponseRecorder) engineruns.Response {
	t.Helper()
	if w.Code != 202 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("accepted response: %d %s", w.Code, w.Body.String())
	}
	var envelope struct {
		Data engineruns.Response `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil || envelope.Data.TaskID == "" {
		t.Fatalf("task receipt: %v", err)
	}
	return envelope.Data
}
func startWorker(t *testing.T, f *runtime, shutdown time.Duration) *asynq.Server {
	t.Helper()
	worker := asynq.NewServer(f.options, asynq.Config{Concurrency: 1, Queues: map[string]int{f.config.Queue: 1}, TaskCheckInterval: 10 * time.Millisecond, ShutdownTimeout: shutdown})
	if err := worker.Start(f.mux); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(worker.Shutdown)
	return worker
}
func await(t *testing.T, f *runtime, run engineruns.Response, state asynq.TaskState) *asynq.TaskInfo {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		info, err := f.inspector.GetTaskInfo(run.Queue, run.TaskID)
		if err == nil && info.State == state {
			return info
		}
		if time.Now().After(deadline) {
			t.Fatalf("task did not reach %v: state=%v error=%v", state, info, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
func good(w http.ResponseWriter, _ *http.Request) {
	io.WriteString(w, `{"price":123.99,"changed":456.99}`)
}
