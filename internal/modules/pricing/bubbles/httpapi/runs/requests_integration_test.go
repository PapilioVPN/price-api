//go:build integration

package runs_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestBubbleRunRequestsRequireScopeAndValidateBeforeEnqueue(t *testing.T) {
	f := newRequestFixture(t)
	for _, path := range []string{runPath(f.codes[0]), runBatchPath, runAllPath} {
		for _, mask := range []uint64{0, auth.Read, auth.Update, auth.Delete} {
			w := postRun(t, f, path, `{"codes":["x"]}`, mask)
			want := 403
			if mask == 0 {
				want = 401
			}
			if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("run scope gate", path, mask, w.Code)
			}
		}
	}
	r := httptest.NewRequest("POST", runAllPath, nil)
	r.Header.Set("Authorization", "Bearer "+token(t, "other-scope", auth.Create))
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("configured pricing scope ignored", w.Code)
	}
	oversized, _ := json.Marshal(map[string]any{"codes": strings.Fields(strings.Repeat("x ", 101))})
	for _, input := range []struct{ path, body string }{
		{runPath(" "), ""}, {runPath(strings.Repeat("ب", 56)), ""},
		{runBatchPath, `{}`}, {runBatchPath, `null`}, {runBatchPath, `{"codes":null}`}, {runBatchPath, `{"codes":[]}`},
		{runBatchPath, `{"codes":[""]}`}, {runBatchPath, `{"codes":[" "]}`},
		{runBatchPath, `{"codes":["x"],"secret":"must-not-leak"}`}, {runBatchPath, `{"codes":[1]}`},
		{runBatchPath, `{"codes":["x"]} {}`}, {runBatchPath, string(oversized)},
	} {
		w := postRun(t, f, input.path, input.body, auth.Create)
		if w.Code != 400 || strings.Contains(w.Body.String(), "must-not-leak") {
			t.Fatal("invalid run input", w.Code, w.Body.String())
		}
	}
	r = httptest.NewRequest("POST", runBatchPath, strings.NewReader(`{"codes":["x"]}`))
	r.Header.Set("Authorization", "Bearer "+token(t, scope, auth.Create))
	r.Header.Set("Content-Type", "text/plain")
	w = httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	if w.Code != 415 {
		t.Fatal("media type ignored", w.Code)
	}
	if w := postRun(t, f, runBatchPath, `{"codes":["`+strings.Repeat("x", 9000)+`"]}`, auth.Create); w.Code != 413 {
		t.Fatal("body bound ignored", w.Code)
	}
	for _, expired := range []bool{false, true} {
		var ctx context.Context
		var cancel context.CancelFunc
		if expired {
			ctx, cancel = context.WithDeadline(f.ctx, time.Now().Add(-time.Second))
		} else {
			ctx, cancel = context.WithCancel(f.ctx)
			cancel()
		}
		r := httptest.NewRequest("POST", runAllPath, nil).WithContext(ctx)
		r.Header.Set("Authorization", "Bearer "+token(t, scope, auth.Create))
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, r)
		cancel()
		if expired && w.Code != 504 || !expired && w.Body.Len() != 0 {
			t.Fatal("cancellation/deadline ignored", w.Code)
		}
	}
	queues, err := f.inspector.Queues()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range queues {
		if name == f.config.Queue {
			t.Fatal("rejected request enqueued work")
		}
	}
}

func TestBubbleRunExactCodesAndUnavailableQueue(t *testing.T) {
	f := newRequestFixture(t)
	for _, code := range []string{"طلا/۱۸ +", "%2F", "percent%", "batch", "Gold", strings.Repeat("ب", 55)} {
		receipt := acceptedRun(t, postRun(t, f, runPath(code), "", auth.Create))
		info := awaitRun(t, f, receipt, asynq.TaskStatePending)
		var payload map[string]string
		if json.Unmarshal(info.Payload, &payload) != nil || len(payload) != 1 || payload["bubble_code"] != code {
			t.Fatal("code was normalized or decoded twice", code, string(info.Payload))
		}
	}
	if err := f.queue.Close(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{runPath("x"), runBatchPath, runAllPath} {
		w := postRun(t, f, path, `{"codes":["x"]}`, auth.Create)
		if w.Code != 503 || strings.Contains(w.Body.String(), "redis") || strings.Contains(w.Body.String(), "closed") {
			t.Fatal("queue error not safely exposed", w.Code, w.Body.String())
		}
	}
}
