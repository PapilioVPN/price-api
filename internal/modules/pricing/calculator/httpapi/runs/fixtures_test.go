//go:build integration

package runs_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/commands"
	calculatorruns "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/runs"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

const signingKey = "calculator-native-http-test-key"

const pricingScope = "calculator-pricing"

// HTTP request tests own only transport and native queue dependencies; worker
// composition and execution are exercised by the module integration suite.
type requestFixture struct {
	ctx       context.Context
	router    chi.Router
	queue     *asynq.Client
	inspector *asynq.Inspector
	config    settings.CalculatorConfig
	ids       []int64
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
		config: settings.CalculatorConfig{Queue: policy.Queue, Timeout: policy.Timeout, Retention: policy.Retention}, ids: []int64{1}}
	producer := calculatorqueue.Client{Queue: queue, QueueName: policy.Queue, Timeout: policy.Timeout, Retention: policy.Retention}
	calculatorruns.RegisterRoutes(f.router, calculatorruns.Single{Service: commands.SingleRuns{Queue: producer}},
		calculatorruns.Collection{Service: commands.CollectionRuns{Queue: producer, MaxBatchSize: 100}, MaxBodyBytes: 4096}, []byte(signingKey), pricingScope, time.Second)
	return f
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

func request(t *testing.T, f *requestFixture, path, body string, mask uint64) *httptest.ResponseRecorder {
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

func path(id int64) string { return fmt.Sprintf("/admin/assets/%d/pricing/runs", id) }
