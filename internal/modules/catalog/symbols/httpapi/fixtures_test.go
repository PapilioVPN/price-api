//go:build integration

package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/catalog"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

const signingKey = "symbol-http-integration-signing-key"

func fixture(t *testing.T) (http.Handler, *pgxpool.Pool, *testutil.QueryCounter, int64) {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	var assetID int64
	if err := pool.QueryRow(ctx, "INSERT INTO assets (title, code) VALUES ('Gold', 'GOLD') RETURNING id").Scan(&assetID); err != nil {
		t.Fatal(err)
	}
	var router chi.Router
	app := fx.New(fx.NopLogger,
		fx.Supply(pool,
			settings.HTTPConfig{MaxBodyBytes: 1024, DefaultLimit: 2, MaxLimit: 100, MaxBatchSize: 100, RequestTimeout: time.Second},
			settings.AuthConfig{Key: signingKey, PricingScope: "pricing"}),
		fx.Provide(func() chi.Router { return chi.NewRouter() }),
		catalog.Module,
		fx.Populate(&router),
	)
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := app.Stop(ctx); err != nil {
			t.Errorf("catalog module shutdown: %v", err)
		}
	})
	counter.Count.Store(0)
	return router, pool, counter, assetID
}

func token(t *testing.T, scope string, mask uint64) string {
	t.Helper()
	value, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "42", "aud": "admin", "type": "access", "jti": "symbol-http-test",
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
	req.Header.Set("Authorization", "Bearer "+token(t, "pricing", mask))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	return response
}

func data[T any](t *testing.T, response *httptest.ResponseRecorder, status int) T {
	t.Helper()
	if response.Code != status || response.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
	}
	var envelope struct {
		Success bool `json:"success"`
		Data    T    `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil || !envelope.Success {
		t.Fatalf("response envelope = %s, %v", response.Body.String(), err)
	}
	return envelope.Data
}
