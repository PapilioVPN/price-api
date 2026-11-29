//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	calculatorruns "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/runs"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/redis"
	redisstore "github.com/PapilioVPN/price-api/internal/platform/redis"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/shared/money"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

const signingKey = "calculator-native-http-test-key"
const pricingScope = "calculator-pricing"

type runtime struct {
	ctx              context.Context
	router           chi.Router
	pool             *pgxpool.Pool
	queries          *testutil.QueryCounter
	cacheCounter     *testutil.RedisCounter
	prices           pricestore.Repository
	sources          enginestore.Repository
	jobsRedis        *redis.Client
	queue            *asynq.Client
	mux              *asynq.ServeMux
	inspector        *asynq.Inspector
	webSocketConfig  settings.WebSocketConfig
	bridgeConfig     settings.BridgeConfig
	config           settings.CalculatorConfig
	schedule         *calculatorqueue.Schedule
	configurations   *pricestore.ConfigurationCache
	stop             func(context.Context) error
	ids              []int64
	codes            []string
	prefix, rateCode string
}

func newRuntime(t *testing.T, size int) *runtime {
	t.Helper()
	ctx, pool, queries := testutil.Postgres(t)
	_, cache, counter := testutil.Redis(t)
	jobs, err := redisstore.Open(os.Getenv("TEST_PRICE_JOBS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = jobs.Close() })
	f := &runtime{ctx: ctx, pool: pool, queries: queries, cacheCounter: counter, jobsRedis: jobs,
		prices: pricestore.Repository{Client: cache}, sources: enginestore.Repository{Client: cache},
		queue: asynq.NewClientFromRedisClient(jobs), mux: asynq.NewServeMux(), inspector: asynq.NewInspectorFromRedisClient(jobs), prefix: uuid.NewString()}
	f.rateCode = f.prefix + "-rate"
	f.config = settings.CalculatorConfig{ConfigurationCacheTTL: 30 * time.Second, Queue: "calculator-" + uuid.NewString(), Timeout: 5 * time.Second, Retention: time.Hour}
	t.Cleanup(func() {
		if err := f.inspector.DeleteQueue(f.config.Queue, true); err != nil && !errors.Is(err, asynq.ErrQueueNotFound) {
			t.Error(err)
		}
		_ = f.inspector.Close()
		_ = f.queue.Close()
	})
	startModule(t, f)
	var rateID int64
	if err := pool.QueryRow(ctx, "INSERT INTO assets(title,code) VALUES('Dollar',$1) RETURNING id", f.rateCode).Scan(&rateID); err != nil {
		t.Fatal(err)
	}
	// This fixture seeds native source quotes, not live provider HTTP. HTTP fetches
	// remain an engine responsibility; calculator must use the existing cache.
	rows, err := pool.Query(ctx, `WITH a AS (
 INSERT INTO assets(title,code) SELECT 'Asset',$1||'-a-'||n FROM generate_series(1,$2::int) n RETURNING id,code
 ), settings AS (
 INSERT INTO asset_pricing_settings(asset_id,is_active,interval_ns,aggregation,group_priorities)
 SELECT id,true,5000000000,'mean',jsonb_build_array(jsonb_build_object('GroupCode',$1::text||'-g','Priority',1)) FROM a
 ) SELECT id,code FROM a ORDER BY id`, f.prefix, size)
	if err != nil {
		t.Fatal(err)
	}
	pairs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (struct {
		ID   int64
		Code string
	}, error) {
		var pair struct {
			ID   int64
			Code string
		}
		err := row.Scan(&pair.ID, &pair.Code)
		return pair, err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range pairs {
		f.ids = append(f.ids, pair.ID)
		f.codes = append(f.codes, pair.Code)
	}
	statements := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO source_groups(title,code) VALUES('Group',$1)`, []any{f.prefix + "-g"}},
		{`INSERT INTO providers(group_id,title,code) SELECT id,'Provider',$1||'-p' FROM source_groups`, []any{f.prefix}},
		{`INSERT INTO fetchers(provider_id,title,code,request,poll_interval_ns) SELECT id,'Request',$1||'-f','{}',1 FROM providers`, []any{f.prefix}},
		{`INSERT INTO symbols(asset_id,title,code,currency) SELECT id,'Symbol',code||'-s','usd' FROM assets WHERE id=ANY($1::bigint[])`, []any{f.ids}},
		{`INSERT INTO symbol_conversions(symbol_id,to_currency,multiplier,divisor,exchange_rate_code,rounding_increment) SELECT id,'rial','1','1',$1,1 FROM symbols`, []any{f.rateCode}},
		{`INSERT INTO extractors(fetcher_id,symbol_id,title,code,format,fields) SELECT f.id,s.id,'Mapping',s.code||'-x','json','{}' FROM fetchers f CROSS JOIN symbols s`, nil},
	}
	for _, statement := range statements {
		if _, err := pool.Exec(ctx, statement.sql, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	price := int64(100000)
	if err := f.prices.Save(ctx, domain.Result{RunID: "rate", AssetID: rateID, AssetCode: f.rateCode, Status: domain.StatusSuccess, Currency: "rial", Amounts: money.Amounts{Price: &price}, ObservedAt: time.Unix(1, 0).UTC()}); err != nil {
		t.Fatal(err)
	}
	observation := enginedomain.FetcherObservation{Run: enginedomain.FetcherRun{RunID: "source", FetcherCode: f.prefix + "-f", ProviderCode: f.prefix + "-p", Status: enginedomain.FetcherSuccess}}
	for _, code := range f.codes {
		value, buy, sell, fee := int64(101), int64(0), int64(103), int64(-1)
		field := func(n *int64) *enginedomain.FieldResult {
			return &enginedomain.FieldResult{Value: n, Status: enginedomain.FieldAvailable, Raw: json.RawMessage(`"source-value"`)}
		}
		q := enginedomain.Quote{RunID: "source", SymbolCode: code + "-s", ExtractorCode: code + "-s-x", FetcherCode: f.prefix + "-f", ProviderCode: f.prefix + "-p", GroupCode: f.prefix + "-g", Currency: "usd", ObservedAt: time.Unix(2, 0).UTC(), Status: enginedomain.ExtractorSuccess,
			Fields: enginedomain.Fields{Price: field(&value), BuyPrice: field(&buy), SellPrice: field(&sell), Fee: field(&fee)}}
		observation.Extractors = append(observation.Extractors, enginedomain.ExtractorObservation{Quote: q, Run: enginedomain.ExtractorRun{RunID: "source", ExtractorCode: q.ExtractorCode, FetcherCode: q.FetcherCode, SymbolCode: q.SymbolCode, Status: enginedomain.ExtractorSuccess}})
	}
	if err := f.sources.Save(ctx, observation); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		for _, code := range f.codes {
			if err := cache.Del(cleanup, "pricing:engine:quotes:"+code+"-s", "pricing:engine:extractors:"+code+"-s-x").Err(); err != nil {
				t.Error(err)
			}
		}
		if err := cache.Del(cleanup, "pricing:engine:fetchers:"+f.prefix+"-f").Err(); err != nil {
			t.Error(err)
		}
		codes := append(append([]string{}, f.codes...), f.rateCode)
		for _, key := range []string{"assets:price", "pricing:calculator:runs"} {
			if err := cache.HDel(cleanup, key, codes...).Err(); err != nil {
				t.Error(err)
			}
		}
	})
	f.queries.Count.Store(0)
	f.cacheCounter.Reset()
	return f
}

func startModule(t *testing.T, f *runtime) {
	t.Helper()
	f.mux = asynq.NewServeMux()
	var router chi.Router
	var schedule *calculatorqueue.Schedule
	app := fx.New(fx.NopLogger, fx.Supply(f.bridgeConfig, f.webSocketConfig),
		fx.Supply(fx.Annotate(f.jobsRedis, fx.ResultTags(`name:"jobs"`))),
		fx.Supply(f.pool, f.prices.Client, f.queue, f.mux, f.config,
			settings.HTTPConfig{MaxBodyBytes: 4096, MaxBatchSize: 100, RequestTimeout: time.Second},
			settings.AuthConfig{Key: signingKey, PricingScope: pricingScope}),
		fx.Provide(func() chi.Router { return chi.NewRouter() }), assets.Module, calculator.Module, fx.Decorate(func(value *calculatorqueue.Schedule) *calculatorqueue.Schedule {
			value.Scheduler = asynq.NewSchedulerFromRedisClient(f.jobsRedis, &asynq.SchedulerOpts{HeartbeatInterval: time.Second})
			return value
		}), fx.Decorate(func(store *pricestore.ConfigurationCache) *pricestore.ConfigurationCache {
			store.Key = f.prefix + ":calculator-configuration"
			t.Cleanup(func() { _ = f.prices.Client.Del(context.Background(), store.Key).Err() })
			return store
		}), fx.Populate(&router, &schedule, &f.configurations))
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	f.router, f.schedule, f.stop = router, schedule, app.Stop
}

func token(t *testing.T, scope string, mask uint64) string {
	t.Helper()
	value, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "1", "aud": "admin", "type": "access", "jti": "calculator-test",
		"iat": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(time.Minute).Unix(), "data": map[string]any{"scopes": map[string]uint64{scope: mask}}}).SignedString([]byte(signingKey))
	if err != nil {
		t.Fatal(err)
	}
	return value
}
func request(t *testing.T, f *runtime, path, body string, mask uint64) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if mask != 0 {
		r.Header.Set("Authorization", "Bearer "+token(t, pricingScope, mask))
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	return w
}
func accepted(t *testing.T, w *httptest.ResponseRecorder) calculatorruns.Response {
	t.Helper()
	var envelope struct {
		Data calculatorruns.Response `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil || w.Code != 202 || w.Header().Get("Cache-Control") != "no-store" || envelope.Data.TaskID == "" {
		t.Fatalf("receipt: %d %s, %v", w.Code, w.Body.String(), err)
	}
	return envelope.Data
}
func await(t *testing.T, f *runtime, run calculatorruns.Response, state asynq.TaskState) *asynq.TaskInfo {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		info, err := f.inspector.GetTaskInfo(run.Queue, run.TaskID)
		if err == nil && info.State == state {
			return info
		}
		if time.Now().After(deadline) {
			t.Fatalf("task did not reach %v: %+v, %v", state, info, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
func startWorker(t *testing.T, f *runtime, mux *asynq.ServeMux, shutdown time.Duration) *asynq.Server {
	t.Helper()
	worker := asynq.NewServerFromRedisClient(f.jobsRedis, asynq.Config{Concurrency: 1, Queues: map[string]int{f.config.Queue: 1}, TaskCheckInterval: 10 * time.Millisecond, ShutdownTimeout: shutdown})
	if err := worker.Start(mux); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(worker.Shutdown)
	return worker
}
func path(id int64) string { return fmt.Sprintf("/admin/assets/%d/pricing/runs", id) }
