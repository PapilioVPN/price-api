//go:build integration

package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/catalog"
	"github.com/PapilioVPN/price-api/internal/modules/pricing"
	calculatorstore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/sources"
	redisstore "github.com/PapilioVPN/price-api/internal/platform/redis"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

const signingKey = "pricing-settings-http-integration-key"
const globalBody = `{"engine_enabled":false,"engine_interval":"5s","max_concurrent_fetches":8}`
const assetBody = `{"is_active":false,"interval":"11s","aggregation":"third_quartile","group_priorities":[{"group_code":"LOCAL/نقد","priority":20},{"group_code":"WORLD","priority":0}]}`

func fixture(t *testing.T) (http.Handler, *pgxpool.Pool, *testutil.QueryCounter, int64) {
	t.Helper()
	_, pool, counter := testutil.Postgres(t)
	queue, mux, loginCfg, client := testutil.Jobs(t)
	_, cache, _ := testutil.Redis(t)
	jobsRedis, err := redisstore.Open(os.Getenv("TEST_PRICE_JOBS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = jobsRedis.Close() })
	var router chi.Router
	app := fx.New(fx.NopLogger, fx.Supply(settings.BridgeConfig{}),
		fx.Supply(fx.Annotate(jobsRedis, fx.ResultTags(`name:"jobs"`))),
		fx.Supply(pool, queue, mux, loginCfg, client, cache,
			settings.CalculatorConfig{ConfigurationCacheTTL: 30 * time.Second, Queue: loginCfg.Queue, Timeout: time.Second, Retention: time.Hour},
			settings.ChartsConfig{History: settings.ChartHistoryConfig{MinuteKeep: 30 * 24 * time.Hour, HourKeep: 365 * 24 * time.Hour, CompactionInterval: time.Hour}, MaxReadCandles: 100000, BatchSize: 5000, Interval: time.Minute, FlushInterval: time.Hour, Queue: loginCfg.Queue, Timeout: time.Second, Retention: time.Hour},
			settings.BubblesConfig{Queue: loginCfg.Queue, Timeout: time.Second, Retention: time.Hour},
			settings.EngineConfig{ConfigurationCacheTTL: 30 * time.Second, Queue: loginCfg.Queue, Timeout: time.Minute, Retention: time.Hour, MaxResponseBytes: 4096},
			settings.HTTPConfig{MaxBodyBytes: 65536, MaxBatchSize: 100, DefaultLimit: 2, MaxLimit: 100, RequestTimeout: time.Second},
			settings.AuthConfig{Key: signingKey, PricingScope: "source-pricing"}),
		fx.Provide(func() chi.Router { return chi.NewRouter() }),
		catalog.Module, sources.Module, pricing.Module,
		fx.Decorate(func(value *enginestore.ConfigurationCache) *enginestore.ConfigurationCache {
			value.Key = "test:configuration:" + uuid.NewString()
			t.Cleanup(func() { _ = cache.Del(context.Background(), value.Key).Err() })
			return value
		}), fx.Decorate(func(store *calculatorstore.ConfigurationCache) *calculatorstore.ConfigurationCache {
			store.Key = "test:calculator-configuration:" + uuid.NewString()
			t.Cleanup(func() { _ = cache.Del(context.Background(), store.Key).Err() })
			return store
		}), fx.Populate(&router))
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := app.Stop(ctx); err != nil {
			t.Errorf("module shutdown: %v", err)
		}
	})
	var assetID int64
	if err := pool.QueryRow(t.Context(), "INSERT INTO assets (title, code) VALUES ('Gold', 'GOLD') RETURNING id").Scan(&assetID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "INSERT INTO source_groups (title, code, is_active) VALUES ('Local', 'LOCAL/نقد', FALSE), ('World', 'WORLD', TRUE)"); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	return router, pool, counter, assetID
}

func token(t *testing.T, scope string, mask uint64) string {
	t.Helper()
	value, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "42", "aud": "admin", "type": "access", "jti": "settings-http-test",
		"iat": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(time.Minute).Unix(),
		"data": map[string]any{"scopes": map[string]uint64{scope: mask}},
	}).SignedString([]byte(signingKey))
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func request(t *testing.T, router http.Handler, method, path, body string, mask uint64) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token(t, "source-pricing", mask))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	return response
}

func data[T any](t *testing.T, response *httptest.ResponseRecorder, status int) T {
	t.Helper()
	if response.Code != status || response.Header().Get("Content-Type") != "application/json" || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("response=%d %s", response.Code, response.Body.String())
	}
	var envelope struct {
		Success bool `json:"success"`
		Data    T    `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil || !envelope.Success {
		t.Fatalf("response envelope: %s, %v", response.Body.String(), err)
	}
	return envelope.Data
}

func assetPath(id int64) string { return fmt.Sprintf("/admin/assets/%d/pricing-settings", id) }
