//go:build integration

package configurations_test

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
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/sources"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

const signingKey = "login-http-integration-test-key"

type loginRuntime struct {
	router     http.Handler
	pool       *pgxpool.Pool
	counter    *testutil.QueryCounter
	providerID int64
	client     *asynq.Client
	mux        *asynq.ServeMux
	config     settings.LoginConfig
}

func fixture(t *testing.T) (http.Handler, *pgxpool.Pool, *testutil.QueryCounter, int64) {
	f := newRuntime(t)
	return f.router, f.pool, f.counter, f.providerID
}

func newRuntime(t *testing.T) loginRuntime {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	queue, mux, loginCfg, client := testutil.Jobs(t)
	var router chi.Router
	app := fx.New(fx.NopLogger,
		fx.Supply(pool, queue, mux, loginCfg, client, settings.HTTPConfig{MaxBodyBytes: 8192, MaxBatchSize: 100, RequestTimeout: 250 * time.Millisecond},
			settings.AuthConfig{Key: signingKey, PricingScope: "source-pricing"}),
		fx.Provide(func() chi.Router { return chi.NewRouter() }), sources.Module, fx.Populate(&router))
	if err := app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := app.Stop(ctx); err != nil {
			t.Errorf("stop source modules: %v", err)
		}
	})
	var id int64
	if err := pool.QueryRow(ctx, `WITH g AS (INSERT INTO source_groups (title, code) VALUES ('Test', 'TEST') RETURNING id)
		INSERT INTO providers (group_id, title, code) SELECT id, 'Test', 'TEST' FROM g RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	return loginRuntime{router: router, pool: pool, counter: counter, providerID: id, client: queue, mux: mux, config: loginCfg}
}

func token(t *testing.T, scope string, mask uint64) string {
	t.Helper()
	value, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "42", "aud": "admin", "type": "access", "jti": "login-http-test",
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
		t.Fatalf("response = %d %s", response.Code, response.Body.String())
	}
	var envelope struct {
		Success bool `json:"success"`
		Data    T    `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil || !envelope.Success {
		t.Fatalf("invalid envelope: %v", err)
	}
	return envelope.Data
}

func configuration() string {
	return `{"is_active":true,"inputs":{"username":"کاربر","password":"test-only"},"steps":[
		{"code":"login","request":{"method":"POST","url":"https://example.invalid/login","timeout":"2s",
		"headers":{"X-Test":["one","two"]},"query":{"tag":["a","b"]},"body":"{{json .Inputs.username}}"},
		"success":{"status_codes":[200],"checks":[{"selector":{"source":"json_path","path":"$.user"},"operator":"present"}]},
		"capture":[{"name":"token","selector":{"source":"json_path","path":"$.user.token"},"required":false}]},
		{"code":"fallback","when":{"step":"login","match":{"checks":[{"selector":{"source":"json_path","path":"$.user"},"operator":"equal","value":null}]}},
		"request":{"method":"GET","url":"https://example.invalid/fallback","timeout":"500ms"},"success":{"status_codes":[200]},
		"capture":[{"name":"token","selector":{"source":"header","path":"X-Token"},"required":true}]}],
		"outputs":{"Authorization":"Bearer {{.Values.token}}"},
		"auto_login":{"enabled":true,"on_missing_credentials":true,"triggers":[{"status_codes":[401]}]}}`
}
