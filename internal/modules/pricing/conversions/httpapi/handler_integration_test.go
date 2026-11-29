//go:build integration

package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions"
	conversionhttp "github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/httpapi"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

const signingKey = "conversion-http-test-key"
const body = `{"to_currency":"rial","multiplier":"0.750","divisor":"31.1034768","exchange_rate_code":"USD","rounding_increment":100}`

func fixture(t *testing.T, size int) (http.Handler, *pgxpool.Pool, *testutil.QueryCounter, []int64) {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	if _, err := pool.Exec(ctx, "INSERT INTO assets (title,code) VALUES ('Gold','GOLD'), ('Dollar','USD')"); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `INSERT INTO symbols (asset_id,title,code,currency)
		SELECT a.id,'Quote ' || n, 'QUOTE_' || n, 'usd' FROM assets a
		CROSS JOIN generate_series(1,$1::int) n WHERE a.code='GOLD' RETURNING id`, size)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	var router chi.Router
	app := fx.New(fx.NopLogger, fx.Supply(pool,
		settings.HTTPConfig{MaxBodyBytes: 2048, MaxBatchSize: 100, RequestTimeout: time.Second},
		settings.AuthConfig{Key: signingKey, PricingScope: "source-pricing"}),
		fx.Provide(func() chi.Router { return chi.NewRouter() }), conversions.Module, fx.Populate(&router))
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	counter.Count.Store(0)
	return router, pool, counter, ids
}

func token(t *testing.T, scope string, mask uint64) string {
	t.Helper()
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "42", "aud": "admin", "type": "access", "jti": "conversion-http",
		"iat": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(time.Minute).Unix(),
		"data": map[string]any{"scopes": map[string]uint64{scope: mask}},
	}).SignedString([]byte(signingKey))
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func request(t *testing.T, router http.Handler, method, path, content string, mask uint64) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(content))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token(t, "source-pricing", mask))
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	return res
}

func data[T any](t *testing.T, res *httptest.ResponseRecorder, status int) T {
	t.Helper()
	if res.Code != status || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("response %d: %s", res.Code, res.Body.String())
	}
	var value struct {
		Success bool `json:"success"`
		Data    T    `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &value); err != nil || !value.Success {
		t.Fatalf("response body: %s, %v", res.Body.String(), err)
	}
	return value.Data
}

func path(id int64) string { return fmt.Sprintf("/admin/symbols/%d/conversion", id) }

func TestConversionHTTPLifecycle(t *testing.T) {
	router, pool, counter, ids := fixture(t, 1)
	if res := request(t, router, "GET", path(ids[0]), "", auth.Read); res.Code != 404 {
		t.Fatalf("missing configuration: %d", res.Code)
	}
	counter.Count.Store(0)
	saved := data[conversionhttp.Response](t, request(t, router, "PUT", path(ids[0]), body, auth.Update), 200)
	if counter.Count.Load() != 3 || saved.SymbolCode != "QUOTE_1" || saved.AssetCode != "GOLD" || saved.FromCurrency != "usd" || saved.Divisor != "31.1034768" {
		t.Fatalf("save: %+v queries=%d", saved, counter.Count.Load())
	}
	counter.Count.Store(0)
	got := data[conversionhttp.Response](t, request(t, router, "GET", path(ids[0]), "", auth.Read), 200)
	if !reflect.DeepEqual(got, saved) || counter.Count.Load() != 1 {
		t.Fatalf("read: %+v queries=%d", got, counter.Count.Load())
	}
	if res := request(t, router, "PUT", path(ids[0]), strings.Replace(body, `"USD"`, `"usd"`, 1), auth.Update); res.Code != 404 {
		t.Fatalf("unknown rate dependency: %d %s", res.Code, res.Body.String())
	}
	if after := data[conversionhttp.Response](t, request(t, router, "GET", path(ids[0]), "", auth.Read), 200); !reflect.DeepEqual(after, saved) {
		t.Fatal("failed replacement changed configuration")
	}
	if _, err := pool.Exec(t.Context(), "UPDATE symbols SET currency='rial' WHERE id=$1", ids[0]); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	replaced := data[conversionhttp.Response](t, request(t, router, "PUT", path(ids[0]),
		`{"to_currency":"rial","multiplier":"1","divisor":"4.331802","rounding_increment":1000}`, auth.Update), 200)
	if counter.Count.Load() != 2 || replaced.ExchangeRateCode != "" || replaced.FromCurrency != "rial" ||
		replaced.RoundingIncrement != 1000 || !replaced.CreatedAt.Equal(saved.CreatedAt) {
		t.Fatalf("replacement/clear dependency: %+v queries=%d", replaced, counter.Count.Load())
	}
	deleted := data[conversionhttp.Response](t, request(t, router, "DELETE", path(ids[0]), "", auth.Delete), 200)
	if !reflect.DeepEqual(deleted, replaced) {
		t.Fatal("delete returned another definition")
	}
	if res := request(t, router, "DELETE", path(ids[0]), "", auth.Delete); res.Code != 404 {
		t.Fatalf("repeat deletion: %d", res.Code)
	}
	var count int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM symbols").Scan(&count); err != nil || count != 1 {
		t.Fatalf("configuration delete changed catalog: %d, %v", count, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("HTTP retained a connection")
	}
}

func TestConversionHTTPNativeSetsAndCompleteSnapshot(t *testing.T) {
	router, pool, counter, ids := fixture(t, 123)
	if _, err := pool.Exec(t.Context(), `INSERT INTO symbol_conversions
		(symbol_id,to_currency,multiplier,divisor,exchange_rate_code,rounding_increment)
		SELECT id,'rial','0.750','31.1034768','USD',100 FROM symbols`); err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 10, 100} {
		query := "/admin/symbols/batch/conversions?ids=" + fmt.Sprint(ids[0])
		for _, id := range ids[1:size] {
			query += "&ids=" + fmt.Sprint(id)
		}
		counter.Count.Store(0)
		got := data[[]conversionhttp.Response](t, request(t, router, "GET", query, "", auth.Read), 200)
		if len(got) != size || counter.Count.Load() != 1 {
			t.Fatalf("set size=%d returned=%d queries=%d", size, len(got), counter.Count.Load())
		}
	}
	counter.Count.Store(0)
	all := data[[]conversionhttp.Response](t, request(t, router, "GET", "/admin/pricing/conversions", "", auth.Read), 200)
	if len(all) != 123 || counter.Count.Load() != 1 || all[0].SymbolID != ids[0] || all[122].SymbolID != ids[122] {
		t.Fatalf("snapshot truncated or performed per-row reads: %d queries=%d", len(all), counter.Count.Load())
	}
}

func TestConversionHTTPValidationAndPermissions(t *testing.T) {
	router, _, counter, ids := fixture(t, 1)
	for _, test := range []struct {
		method, path string
		mask         uint64
	}{
		{"GET", path(ids[0]), auth.Read}, {"PUT", path(ids[0]), auth.Update}, {"DELETE", path(ids[0]), auth.Delete},
		{"GET", "/admin/symbols/batch/conversions?ids=1", auth.Read}, {"GET", "/admin/pricing/conversions", auth.Read},
	} {
		for _, credentials := range []struct {
			value  string
			status int
		}{
			{"", 401}, {token(t, "system", 15), 403}, {token(t, "source-pricing", 15&^test.mask), 403},
		} {
			counter.Count.Store(0)
			req := httptest.NewRequest(test.method, test.path, strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+credentials.value)
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			if res.Code != credentials.status || counter.Count.Load() != 0 || res.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("permission: %s %s: %d queries=%d", test.method, test.path, res.Code, counter.Count.Load())
			}
		}
	}
	for _, content := range []string{"{}", "null", strings.Replace(body, `"rounding_increment":100`, `"rounding_increment":null`, 1),
		strings.Replace(body, `"multiplier":"0.750"`, `"multiplier":0.750`, 1),
		strings.Replace(body, `"divisor":"31.1034768"`, `"divisor":"0"`, 1),
		strings.Replace(body, `"to_currency":"rial"`, `"to_currency":"other"`, 1),
		strings.Replace(body, `"to_currency":"rial"`, `"from_currency":"rial","to_currency":"rial"`, 1),
		body + body,
	} {
		if res := request(t, router, "PUT", path(ids[0]), content, auth.Update); res.Code != 400 {
			t.Fatalf("invalid input accepted: %s: %d %s", content, res.Code, res.Body.String())
		}
	}
	if res := request(t, router, "PUT", path(ids[0]), strings.Repeat(" ", 2049), auth.Update); res.Code != 413 {
		t.Fatalf("body bound: %d", res.Code)
	}
	for _, query := range []string{"/admin/symbols/0/conversion", "/admin/symbols/batch/conversions", "/admin/symbols/batch/conversions?ids=0",
		"/admin/symbols/batch/conversions?" + strings.Repeat("ids=1&", 101)} {
		counter.Count.Store(0)
		if res := request(t, router, "GET", query, "", auth.Read); res.Code != 400 || counter.Count.Load() != 0 {
			t.Fatalf("invalid identity/set: %d queries=%d", res.Code, counter.Count.Load())
		}
	}
}

func TestConversionHTTPDeadlineAndSanitizedStorageFailure(t *testing.T) {
	router, pool, _, ids := fixture(t, 1)
	borrowed, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	res := request(t, router, "GET", path(ids[0]), "", auth.Read)
	borrowed.Release()
	if res.Code != 504 || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("blocked read ignored deadline: %d acquired=%d", res.Code, pool.Stat().AcquiredConns())
	}
	if _, err := pool.Exec(t.Context(), "DROP TABLE symbol_conversions"); err != nil {
		t.Fatal(err)
	}
	res = request(t, router, "GET", path(ids[0]), "", auth.Read)
	if res.Code != 500 || strings.Contains(res.Body.String(), "symbol_conversions") || strings.Contains(res.Body.String(), "SELECT") {
		t.Fatalf("storage failure exposed implementation details: %d %s", res.Code, res.Body.String())
	}
}
