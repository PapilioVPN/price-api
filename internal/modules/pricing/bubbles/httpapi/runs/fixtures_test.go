//go:build integration

package runs_test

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
	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/commands"
	bubbleruns "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/httpapi/runs"
	bubblequeue "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/asynq"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

// Run-request tests register the real queue producer without starting module
// lifecycles or supplying pricing inputs. Full execution has its own suite.
type runFixture struct {
	ctx       context.Context
	router    chi.Router
	queue     *asynq.Client
	inspector *asynq.Inspector
	config    settings.BubblesConfig
	codes     []string
}

func newRequestFixture(t *testing.T) *runFixture {
	t.Helper()
	queue, _, policy, _ := testutil.Jobs(t)
	options, err := asynq.ParseRedisURI(os.Getenv("TEST_PRICE_JOBS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	inspector := asynq.NewInspector(options)
	t.Cleanup(func() { _ = inspector.Close() })
	f := &runFixture{ctx: t.Context(), router: chi.NewRouter(), queue: queue, inspector: inspector,
		config: settings.BubblesConfig{Queue: policy.Queue, Timeout: policy.Timeout, Retention: policy.Retention}, codes: []string{"GOLD"}}
	producer := bubblequeue.Client{Queue: queue, QueueName: policy.Queue, Timeout: policy.Timeout, Retention: policy.Retention}
	bubbleruns.RegisterRoutes(f.router, bubbleruns.Single{Service: commands.SingleRuns{Queue: producer}},
		bubbleruns.Collection{Service: commands.CollectionRuns{Queue: producer, MaxBatchSize: 100}, MaxBodyBytes: 8192}, []byte(signingKey), scope, time.Second)
	return f
}

func runPath(code string) string {
	return "/admin/bubbles/codes/" + url.PathEscape(code) + "/pricing/runs"
}

func postRun(t *testing.T, f *runFixture, path, body string, mask uint64) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if mask != 0 {
		r.Header.Set("Authorization", "Bearer "+token(t, scope, mask))
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	return w
}

func acceptedRun(t *testing.T, w *httptest.ResponseRecorder) bubbleruns.Response {
	t.Helper()
	var result struct {
		Data bubbleruns.Response `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != 202 || w.Header().Get("Cache-Control") != "no-store" || result.Data.TaskID == "" {
		t.Fatalf("receipt: %d %s %v", w.Code, w.Body.String(), err)
	}
	return result.Data
}

func awaitRun(t *testing.T, f *runFixture, receipt bubbleruns.Response, state asynq.TaskState) *asynq.TaskInfo {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		info, err := f.inspector.GetTaskInfo(receipt.Queue, receipt.TaskID)
		if err == nil && info.State == state {
			return info
		}
		if time.Now().After(deadline) {
			t.Fatalf("task did not reach %v: %+v %v", state, info, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

const runBatchPath = "/admin/bubbles/batch/pricing/runs"
const runAllPath = "/admin/pricing/bubbles/runs"

const signingKey = "bubble-settings-http-test-key"

const scope = "bubble-reference-pricing"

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
