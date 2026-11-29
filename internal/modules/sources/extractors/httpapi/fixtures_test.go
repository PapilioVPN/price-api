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
	"github.com/PapilioVPN/price-api/internal/modules/sources"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

const signingKey = "extractor-http-integration-signing-key"

func fixture(t *testing.T) (http.Handler, *pgxpool.Pool, *testutil.QueryCounter, int64, int64) {
	t.Helper()
	_, pool, counter := testutil.Postgres(t)
	queue, mux, loginCfg, client := testutil.Jobs(t)
	var router chi.Router
	app := fx.New(
		fx.NopLogger,
		fx.Supply(pool, queue, mux, loginCfg, client,
			settings.HTTPConfig{MaxBodyBytes: 1024, DefaultLimit: 2, MaxLimit: 100, MaxBatchSize: 100, RequestTimeout: time.Second},
			settings.AuthConfig{Key: signingKey, PricingScope: "source-pricing"},
		),
		fx.Provide(func() chi.Router { return chi.NewRouter() }),
		sources.Module, catalog.Module,
		fx.Populate(&router),
	)
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := app.Stop(ctx); err != nil {
			t.Errorf("extractor module shutdown: %v", err)
		}
	})
	var groupID int64
	if err := pool.QueryRow(t.Context(), "INSERT INTO source_groups (title, code) VALUES ('Domestic', 'DOMESTIC') RETURNING id").Scan(&groupID); err != nil {
		t.Fatal(err)
	}
	var providerID int64
	if err := pool.QueryRow(t.Context(), "INSERT INTO providers (group_id, title, code, credentials) VALUES ($1, 'Union', 'UNION', '{\"token\":\"old-token\"}') RETURNING id", groupID).Scan(&providerID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "INSERT INTO logins (provider_id, is_active) VALUES ($1, false)", providerID); err != nil {
		t.Fatal(err)
	}
	var fetcherID, symbolID int64
	if err := pool.QueryRow(t.Context(), `INSERT INTO fetchers (provider_id, title, code, request, poll_interval_ns)
 VALUES ($1, 'Quotes', 'QUOTES', '{"Method":"GET","URL":"https://example.invalid/quotes","Timeout":1000000000}', 5000000000) RETURNING id`, providerID).Scan(&fetcherID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(), `WITH a AS (INSERT INTO assets (title, code) VALUES ('Gold', 'GOLD') RETURNING id)
 INSERT INTO symbols (asset_id, title, code, currency) SELECT id, 'Gold gram', 'GOLD_GRAM', 'rial' FROM a RETURNING id`).Scan(&symbolID); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	return router, pool, counter, fetcherID, symbolID
}

func token(t *testing.T, scope string, mask uint64) string {
	t.Helper()
	value, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "42", "aud": "admin", "type": "access", "jti": "extractor-http-test",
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
