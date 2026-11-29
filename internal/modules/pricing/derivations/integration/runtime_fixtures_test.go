//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/catalog"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator"
	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations"
	derivationqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/infra/asynq"
	groupstore "github.com/PapilioVPN/price-api/internal/modules/sources/groups/infra/postgres"
	redisstore "github.com/PapilioVPN/price-api/internal/platform/redis"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

const runtimeKey = "derived-runtime-only-signing-key"
const runtimeScope = "derived-runtime-pricing"

type derivedRuntime struct {
	router                 chi.Router
	pool                   *pgxpool.Pool
	queries                *testutil.QueryCounter
	prices                 pricestore.Repository
	mux                    *asynq.ServeMux
	queue                  *asynq.Client
	inspector              *asynq.Inspector
	config                 settings.CalculatorConfig
	sourceCode, targetCode string
	base                   pricedomain.Result
	worker                 *asynq.Server
}

func newDerivedRuntime(t *testing.T) *derivedRuntime {
	t.Helper()
	_, pool, queries := testutil.Postgres(t)
	_, cache, _ := testutil.Redis(t)
	queue, mux, policy, _ := testutil.Jobs(t)
	jobs, err := redisstore.Open(os.Getenv("TEST_PRICE_JOBS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = jobs.Close() })
	f := &derivedRuntime{pool: pool, queries: queries, prices: pricestore.Repository{Client: cache}, mux: mux, queue: queue, inspector: asynq.NewInspectorFromRedisClient(jobs), config: settings.CalculatorConfig{Queue: policy.Queue, Timeout: 5 * time.Second, Retention: time.Hour, ConfigurationCacheTTL: time.Second}}
	t.Cleanup(func() { _ = f.inspector.Close() })
	var router chi.Router
	app := fx.New(fx.NopLogger, fx.Supply(settings.BridgeConfig{}), fx.Supply(pool, cache, queue, mux, f.config,
		fx.Annotate(jobs, fx.ResultTags(`name:"jobs"`)), groupstore.Repository{DB: pool},
		settings.BubblesConfig{Queue: policy.Queue, Timeout: 5 * time.Second, Retention: time.Hour},
		settings.HTTPConfig{MaxBodyBytes: 8192, MaxBatchSize: 100, DefaultLimit: 10, MaxLimit: 100, RequestTimeout: time.Second}, settings.AuthConfig{Key: runtimeKey, PricingScope: runtimeScope}),
		fx.Provide(func() chi.Router { return chi.NewRouter() }), catalog.Module, calculator.Module, derivations.Module, bubbles.Module, fx.Populate(&router))
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	f.router = router
	prefix := uuid.NewString()
	f.sourceCode = prefix + "-base"
	f.targetCode = prefix + "-derived"
	var id int64
	if err := pool.QueryRow(t.Context(), "INSERT INTO assets(title,code)VALUES('Base',$1)RETURNING id", f.sourceCode).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "INSERT INTO assets(title,code)VALUES('Derived',$1)", f.targetCode); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "INSERT INTO asset_derivations(asset_code,source_asset_code,multiplier,divisor,rounding_increment)VALUES($1,$2,'4.331802','1',1000)", f.targetCode, f.sourceCode); err != nil {
		t.Fatal(err)
	}
	f.base = source()
	f.base.AssetID = id
	f.base.AssetCode = f.sourceCode
	if err := f.prices.Save(t.Context(), f.base); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, key := range []string{"assets:price", "pricing:calculator:runs"} {
			_ = cache.HDel(context.Background(), key, f.sourceCode, f.targetCode).Err()
		}
	})
	f.queries.Count.Store(0)
	return f
}
func (f *derivedRuntime) start(t *testing.T) {
	t.Helper()
	options, err := asynq.ParseRedisURI(os.Getenv("TEST_PRICE_JOBS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	f.worker = asynq.NewServer(options, asynq.Config{Concurrency: 1, Queues: map[string]int{f.config.Queue: 1}, TaskCheckInterval: 10 * time.Millisecond, ShutdownTimeout: time.Second})
	if err := f.worker.Start(f.mux); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.worker.Shutdown)
}
func (f *derivedRuntime) events() calculatorqueue.Client {
	return calculatorqueue.Client{Queue: f.queue, QueueName: f.config.Queue, Timeout: f.config.Timeout, Retention: f.config.Retention}
}
func (f *derivedRuntime) producer() derivationqueue.Client {
	return derivationqueue.Client{Queue: f.queue, QueueName: f.config.Queue, Timeout: f.config.Timeout, Retention: f.config.Retention}
}
func (f *derivedRuntime) await(t *testing.T, id string, state asynq.TaskState) *asynq.TaskInfo {
	t.Helper()
	end := time.Now().Add(7 * time.Second)
	for {
		info, err := f.inspector.GetTaskInfo(f.config.Queue, id)
		if err == nil && info.State == state {
			return info
		}
		if time.Now().After(end) {
			t.Fatalf("task did not reach %v: %+v %v", state, info, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
func (f *derivedRuntime) post(t *testing.T, path, body string, mask uint64) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if mask != 0 {
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "1", "aud": "admin", "type": "access", "jti": "derived-runtime", "iat": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(time.Minute).Unix(), "data": map[string]any{"scopes": map[string]uint64{runtimeScope: mask}}}).SignedString([]byte(runtimeKey))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	return w
}
func derivationRunPath(code string) string {
	return "/admin/assets/codes/" + url.PathEscape(code) + "/derivation/runs"
}
func receipt(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var v struct {
		Data struct {
			TaskID string `json:"task_id"`
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != 202 || v.Data.TaskID == "" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("receipt: %d %s %v", w.Code, w.Body.String(), err)
	}
	return v.Data.TaskID
}
