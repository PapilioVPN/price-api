//go:build integration

package runs_test

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/commands"
	engineruns "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/httpapi/runs"
	enginequeue "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/asynq"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

const key = "engine-native-http-test-key"

// Request tests register only HTTP services and the native queue. They have no
// configuration reader, source gateway, pipeline or scheduler to execute.
type requestFixture struct {
	ctx        context.Context
	router     chi.Router
	queue      *asynq.Client
	inspector  *asynq.Inspector
	config     settings.EngineConfig
	ids        []int64
	providerID int64
}

func newRequestFixture(t *testing.T) *requestFixture {
	t.Helper()
	queue, _, policy, _ := testutil.Jobs(t)
	options, err := asynq.ParseRedisURI(os.Getenv("TEST_PRICE_JOBS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	inspector := asynq.NewInspector(options)
	t.Cleanup(func() { _ = inspector.Close() })
	f := &requestFixture{ctx: t.Context(), router: chi.NewRouter(), queue: queue, inspector: inspector,
		config: settings.EngineConfig{Queue: policy.Queue, Timeout: policy.Timeout, Retention: policy.Retention}, ids: []int64{1}, providerID: 1}
	producer := enginequeue.Client{Queue: queue, QueueName: policy.Queue, Timeout: policy.Timeout, Retention: policy.Retention}
	engineruns.RegisterRoutes(f.router, engineruns.Single{Service: commands.SingleRuns{Queue: producer}},
		engineruns.Collection{Service: commands.CollectionRuns{Queue: producer, MaxBatchSize: 100}, MaxBodyBytes: 4096}, []byte(key), "engine-pricing", time.Second)
	return f
}

func token(t *testing.T, scope string, mask uint64) string {
	t.Helper()
	value, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "1", "aud": "admin", "type": "access", "jti": "engine-test",
		"iat": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(time.Minute).Unix(), "data": map[string]any{"scopes": map[string]uint64{scope: mask}}}).SignedString([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func request(t *testing.T, f *requestFixture, path, body string, mask uint64) *httptest.ResponseRecorder {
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
