//go:build integration

package runs_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestEngineRunRequestsEnforceScopeBoundsAndQueueAvailability(t *testing.T) {
	f := newRequestFixture(t)
	paths := []string{fmt.Sprintf("/admin/fetchers/%d/runs", f.ids[0]), "/admin/fetchers/batch/runs", "/admin/pricing/engine/runs", fmt.Sprintf("/admin/providers/%d/fetchers/runs", f.providerID)}
	for _, path := range paths {
		if got := request(t, f, path, `{"ids":[1]}`, 0); got.Code != 401 {
			t.Fatalf("public engine request: %d", got.Code)
		}
		if got := request(t, f, path, `{"ids":[1]}`, auth.Read|auth.Update|auth.Delete); got.Code != 403 {
			t.Fatalf("engine permission: %d", got.Code)
		}
	}
	req := httptest.NewRequest("POST", paths[0], nil)
	req.Header.Set("Authorization", "Bearer "+token(t, "pricing", auth.Create))
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatal("configured Core pricing scope was ignored")
	}
	for _, test := range []struct {
		path, body string
		status     int
	}{
		{"/admin/fetchers/0/runs", "", 400}, {"/admin/providers/-1/fetchers/runs", "", 400},
		{"/admin/fetchers/batch/runs", `{}`, 400}, {"/admin/fetchers/batch/runs", `{"ids":null}`, 400},
		{"/admin/fetchers/batch/runs", `{"ids":[0]}`, 400}, {"/admin/fetchers/batch/runs", `{"ids":[1],"mode":"all"}`, 400},
		{"/admin/fetchers/batch/runs", `{"ids":[1]} {}`, 400},
		{"/admin/fetchers/batch/runs", `{"ids":[` + strings.Repeat("1,", 100) + `1]}`, 400},
		{"/admin/fetchers/batch/runs", `{"ids":[1],"padding":"` + strings.Repeat("a", 5000) + `"}`, 413},
	} {
		if got := request(t, f, test.path, test.body, auth.Create); got.Code != test.status {
			t.Fatalf("invalid request %s: %d %s", test.path, got.Code, got.Body.String())
		}
	}
	queues, err := f.inspector.Queues()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range queues {
		if name == f.config.Queue {
			t.Fatal("invalid request enqueued work")
		}
	}
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	req = httptest.NewRequest("POST", paths[0], nil).WithContext(ctx)
	req.Header.Set("Authorization", "Bearer "+token(t, "engine-pricing", auth.Create))
	f.router.ServeHTTP(httptest.NewRecorder(), req)
	if err := f.queue.Close(); err != nil {
		t.Fatal(err)
	}
	if got := request(t, f, paths[0], "", auth.Create); got.Code != 503 || strings.Contains(got.Body.String(), "redis:") {
		t.Fatalf("queue outage: %d %s", got.Code, got.Body.String())
	}
}
