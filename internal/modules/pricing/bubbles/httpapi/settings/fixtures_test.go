//go:build integration

package settings_test

import (
	"context"
	"encoding/json"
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
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles"
	groupstore "github.com/PapilioVPN/price-api/internal/modules/sources/groups/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

const signingKey = "bubble-settings-http-test-key"
const scope = "bubble-reference-pricing"
const body = `{"symbol_codes":["XAU"],"aggregation":"median","group_priorities":[{"group_code":"WORLD","priority":0}]}`
const allPath = "/admin/pricing/bubble-settings"
const batchPath = "/admin/bubbles/batch/pricing-settings"

func path(code string) string {
	return "/admin/bubbles/codes/" + url.PathEscape(code) + "/pricing-settings"
}

func fixture(t *testing.T) (http.Handler, *pgxpool.Pool, *testutil.QueryCounter) {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	_, cache, _ := testutil.Redis(t)
	queue, mux, policy, _ := testutil.Jobs(t)
	if _, err := pool.Exec(ctx, `INSERT INTO assets(title,code,is_active) VALUES('Gold','GOLD',FALSE),('Other','OTHER',TRUE);
		INSERT INTO bubbles(title,code,is_active) VALUES('Bubble','GOLD',FALSE),('Independent','INDEPENDENT',FALSE);
		INSERT INTO symbols(asset_id,title,code,currency,is_active) SELECT id,'Ounce','XAU','usd',FALSE FROM assets WHERE code='GOLD';
		INSERT INTO symbols(asset_id,title,code,currency) SELECT id,'Other quote','OTHER_SYMBOL','rial' FROM assets WHERE code='OTHER';
		INSERT INTO source_groups(title,code,is_active) VALUES('World','WORLD',FALSE)`); err != nil {
		t.Fatal(err)
	}
	var router chi.Router
	app := fx.New(fx.NopLogger,
		fx.Supply(pool, cache, queue, mux, groupstore.Repository{DB: pool},
			settings.BubblesConfig{Queue: policy.Queue, Timeout: policy.Timeout, Retention: policy.Retention},
			settings.HTTPConfig{MaxBodyBytes: 8192, MaxBatchSize: 100, RequestTimeout: time.Second, DefaultLimit: 2, MaxLimit: 100},
			settings.AuthConfig{Key: signingKey, PricingScope: scope}),
		fx.Provide(func() chi.Router { return chi.NewRouter() }), catalog.Module, bubbles.Module, fx.Populate(&router))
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
		"sub": "42", "aud": "admin", "type": "access", "jti": "bubble-settings-test",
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
	var result struct {
		Success bool `json:"success"`
		Data    T    `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || !result.Success {
		t.Fatal("response body", w.Body.String(), err)
	}
	return result.Data
}

func queries(t *testing.T, pool *pgxpool.Pool, counter *testutil.QueryCounter, want int64) {
	t.Helper()
	if counter.Count.Load() != want || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("queries=%d want=%d acquired=%d", counter.Count.Load(), want, pool.Stat().AcquiredConns())
	}
	counter.Count.Store(0)
}
