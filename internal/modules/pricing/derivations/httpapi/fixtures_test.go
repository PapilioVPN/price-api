//go:build integration

package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/catalog"
	calculatorcommands "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/commands"
	pricebridge "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/bridge"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

const signingKey = "derivation-http-test-signing-key"
const scope = "asset-derivation-access"
const body = `{"source_asset_code":"BASE","multiplier":"4.331802000000000001","divisor":"1","rounding_increment":1000}`
const batchPath = "/admin/assets/batch/derivations"
const allPath = "/admin/pricing/derivations"
const sourceBatchPath = allPath + "/source-assets/batch"

func path(code string) string       { return "/admin/assets/codes/" + url.PathEscape(code) + "/derivation" }
func sourcePath(code string) string { return allPath + "/source-assets/codes/" + url.PathEscape(code) }

func fixture(t *testing.T, size int) (http.Handler, *pgxpool.Pool, *testutil.QueryCounter) {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	if _, err := pool.Exec(ctx, `INSERT INTO assets(title,code,is_active)
		SELECT 'Destination','A'||lpad(n::text,3,'0'),FALSE FROM generate_series(1,$1::int) n`, size); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO assets(title,code,is_active) VALUES('Base','BASE',FALSE),('Other','OTHER',TRUE)`); err != nil {
		t.Fatal(err)
	}
	queue, mux, policy, _ := testutil.Jobs(t)
	_, cache, _ := testutil.Redis(t)
	var router chi.Router
	app := fx.New(fx.NopLogger, fx.Supply(fx.Annotate(&pricebridge.Publisher{}, fx.As(new(calculatorcommands.PricePublisher)))), fx.Supply(pool, queue, mux, cache, settings.CalculatorConfig{Queue: policy.Queue, Timeout: policy.Timeout, Retention: policy.Retention},
		settings.HTTPConfig{MaxBodyBytes: 65536, MaxBatchSize: 100, RequestTimeout: time.Second, DefaultLimit: 2, MaxLimit: 100},
		settings.AuthConfig{Key: signingKey, PricingScope: scope}),
		fx.Provide(func() chi.Router { return chi.NewRouter() }), catalog.Module, derivations.Module, fx.Populate(&router))
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	counter.Count.Store(0)
	return router, pool, counter
}

func token(t *testing.T, name string, mask uint64) string {
	t.Helper()
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "42", "aud": "admin", "type": "access", "jti": "derivation-http-test",
		"iat": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(time.Minute).Unix(),
		"data": map[string]any{"scopes": map[string]uint64{name: mask}},
	}).SignedString([]byte(signingKey))
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func request(t *testing.T, router http.Handler, method, path, content string, mask uint64) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(content))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+token(t, scope, mask))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	return w
}

func data[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("response %d %s", w.Code, w.Body.String())
	}
	var envelope struct {
		Success bool `json:"success"`
		Data    T    `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil || !envelope.Success {
		t.Fatal("response body", w.Body.String(), err)
	}
	return envelope.Data
}

func queries(t *testing.T, pool *pgxpool.Pool, counter *testutil.QueryCounter, want int64) {
	t.Helper()
	if counter.Count.Load() != want || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("queries=%d want=%d acquired=%d", counter.Count.Load(), want, pool.Stat().AcquiredConns())
	}
	counter.Count.Store(0)
}

func batchBody(size int) string {
	items := make([]string, size)
	for i := range items {
		items[i] = fmt.Sprintf(`{"asset_code":"A%03d",%s`, i+1, body[1:])
	}
	return `{"items":[` + strings.Join(items, ",") + `]}`
}
