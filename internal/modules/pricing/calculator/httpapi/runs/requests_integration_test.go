//go:build integration

package runs_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/commands"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	calculatorruns "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/runs"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestCalculatorRunRequestsEnforceScopesAndBoundsBeforeWork(t *testing.T) {
	f := newRequestFixture(t)
	routes := []string{path(f.ids[0]), "/admin/assets/batch/pricing/runs", "/admin/pricing/calculator/runs"}
	for _, route := range routes {
		for _, mask := range []uint64{0, auth.Read, auth.Update} {
			w := request(t, f, route, `{"ids":[1]}`, mask)
			want := http.StatusForbidden
			if mask == 0 {
				want = http.StatusUnauthorized
			}
			if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("%s mask=%d: %d", route, mask, w.Code)
			}
		}
		r := httptest.NewRequest("POST", route, nil)
		r.Header.Set("Authorization", "Bearer "+token(t, "other-scope", auth.Create))
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal("unrelated scope accepted")
		}
	}
	for _, id := range []string{"0", "-1", "not-an-id", "9223372036854775808"} {
		if w := request(t, f, "/admin/assets/"+id+"/pricing/runs", "", auth.Create); w.Code != 400 {
			t.Fatalf("invalid ID %s: %d", id, w.Code)
		}
	}
	for _, body := range []string{"", `null`, `{}`, `{"ids":null}`, `{"ids":[]}`, `{"ids":[0]}`, `{"ids":[-1]}`, `{"ids":["1"]}`, `{"ids":[1],"unknown":true}`, `{"ids":[1]} {}`} {
		if w := request(t, f, "/admin/assets/batch/pricing/runs", body, auth.Create); w.Code != 400 {
			t.Fatalf("body %s: %d", body, w.Code)
		}
	}
	ids := make([]int64, 101)
	for i := range ids {
		ids[i] = f.ids[0]
	}
	body, _ := json.Marshal(calculatorruns.CollectionRequest{IDs: ids})
	if w := request(t, f, "/admin/assets/batch/pricing/runs", string(body), auth.Create); w.Code != 400 {
		t.Fatal("oversized raw request was deduplicated before checking bound")
	}
	oversized := `{"ids":[` + strings.Repeat(" ", 5000) + `1]}`
	if w := request(t, f, "/admin/assets/batch/pricing/runs", oversized, auth.Create); w.Code != 413 {
		t.Fatalf("body bound: %d", w.Code)
	}
	r := httptest.NewRequest("POST", "/admin/assets/batch/pricing/runs", strings.NewReader(`{"ids":[1]}`))
	r.Header.Set("Authorization", "Bearer "+token(t, pricingScope, auth.Create))
	r.Header.Set("Content-Type", "text/plain")
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	if w.Code != 415 {
		t.Fatal("wrong media type accepted")
	}
	queues, err := f.inspector.Queues()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range queues {
		if name == f.config.Queue {
			t.Fatal("rejected request reached native queue")
		}
	}
}

func TestCalculatorRunQueueFailureIsSanitizedAndPreservesCause(t *testing.T) {
	f := newRequestFixture(t)
	// A separately owned, closed SDK client produces an actual native error without
	// changing the runtime/test queue or closing any shared process pool.
	closed := redis.NewClient(&redis.Options{})
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	queue := calculatorqueue.Client{Queue: asynq.NewClientFromRedisClient(closed), QueueName: f.config.Queue, Timeout: f.config.Timeout, Retention: f.config.Retention, MaxRetry: f.config.MaxRetry}
	if _, err := queue.EnqueueSingle(f.ctx, f.ids[0]); !errors.Is(err, domain.ErrQueueUnavailable) || !errors.Is(err, redis.ErrClosed) {
		t.Fatalf("native queue cause lost: %v", err)
	}
	router := chi.NewRouter()
	calculatorruns.RegisterRoutes(router, calculatorruns.Single{Service: commands.SingleRuns{Queue: queue}},
		calculatorruns.Collection{Service: commands.CollectionRuns{Queue: queue, MaxBatchSize: 100}, MaxBodyBytes: 4096}, []byte(signingKey), pricingScope, time.Second)
	r := httptest.NewRequest("POST", path(f.ids[0]), nil)
	r.Header.Set("Authorization", "Bearer "+token(t, pricingScope, auth.Create))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	if w.Code != 503 || strings.Contains(w.Body.String(), "closed") || strings.Contains(w.Body.String(), "redis:") {
		t.Fatalf("queue failure: %d %s", w.Code, w.Body.String())
	}
	canceled, cancel := context.WithCancel(f.ctx)
	cancel()
	if _, err := queue.EnqueueActive(canceled); err == nil {
		t.Fatal("canceled request accepted by closed native queue")
	}
}
