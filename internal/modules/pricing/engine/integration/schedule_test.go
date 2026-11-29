//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	engineruns "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/httpapi/runs"
	enginequeue "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/asynq"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/tasks"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func saveSchedule(t *testing.T, f *runtime, enabled bool, interval string) {
	t.Helper()
	body := fmt.Sprintf(`{"engine_enabled":%t,"engine_interval":%q,"max_concurrent_fetches":2}`, enabled, interval)
	req := httptest.NewRequest("PUT", "/admin/pricing/settings", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token(t, "engine-pricing", auth.Update))
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("save scheduling settings: %d %s", w.Code, w.Body.String())
	}
}

func scheduleEntry(t *testing.T, f *runtime, spec string) *asynq.SchedulerEntry {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		entries, err := f.inspector.SchedulerEntries()
		if err != nil {
			t.Fatal(err)
		}
		var found *asynq.SchedulerEntry
		for _, entry := range entries {
			for _, option := range entry.Opts {
				if option.Type() == asynq.QueueOpt && option.Value() == f.config.Queue {
					if found != nil {
						t.Fatal("engine registered multiple schedules")
					}
					found = entry
				}
			}
		}
		if spec == "" && found == nil || found != nil && found.Spec == spec {
			return found
		}
		if time.Now().After(deadline) {
			t.Fatalf("schedule did not synchronize to %q", spec)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func scheduledTask(t *testing.T, f *runtime, state asynq.TaskState, previous string, timeout time.Duration) *asynq.TaskInfo {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		var list []*asynq.TaskInfo
		var err error
		if state == asynq.TaskStatePending {
			list, err = f.inspector.ListPendingTasks(f.config.Queue)
		} else {
			list, err = f.inspector.ListCompletedTasks(f.config.Queue)
		}
		if err != nil && !errors.Is(err, asynq.ErrQueueNotFound) {
			t.Fatal(err)
		}
		for _, info := range list {
			if info.Type == enginequeue.TypeScheduled && info.ID != previous {
				return info
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("scheduled engine task did not reach %v", state)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestEngineScheduleExecutesAndUpdatesThroughSettingsAPI(t *testing.T) {
	f := newScheduledRuntime(t, 1, good, time.Second)
	f.ctx = t.Context()
	if _, err := f.pool.Exec(f.ctx, `UPDATE fetchers SET poll_interval_ns=$1`, int64(37*time.Second)); err != nil {
		t.Fatal(err)
	}
	f.queries.Count.Store(0)
	saveSchedule(t, f, true, "5s")
	entry := scheduleEntry(t, f, "@every 5s")
	time.Sleep(1200 * time.Millisecond)
	if f.queries.Count.Load() != 1 {
		t.Fatal("scheduler reread SQL after the committed write")
	}
	if entry.Task.Type() != enginequeue.TypeScheduled || string(entry.Task.Payload()) != "{}" {
		t.Fatal("schedule did not use the identity-free engine protocol")
	}
	worker := startWorker(t, f, time.Second)
	first := scheduledTask(t, f, asynq.TaskStateCompleted, "", 6*time.Second)
	quotes, err := f.store.GetQuotesBySymbolCode(f.ctx, f.symbol)
	if err != nil || len(quotes) != 1 || quotes[0].RunID != first.ID || *quotes[0].Fields.Price.Value != 123 {
		t.Fatal("five-second schedule did not execute HTTP and persist its result")
	}
	if first.Timeout != f.config.Timeout || first.Retention != f.config.Retention || first.MaxRetry != f.config.MaxRetry {
		t.Fatal("scheduled execution ignored configured queue policy")
	}
	saveSchedule(t, f, true, "1s")
	changed := scheduleEntry(t, f, "@every 1s")
	if changed.ID == entry.ID {
		t.Fatal("native manager retained the previous schedule")
	}
	scheduledTask(t, f, asynq.TaskStateCompleted, first.ID, 2*time.Second)
	saveSchedule(t, f, false, "1s")
	scheduleEntry(t, f, "")
	calls := f.calls.Load()
	timer := time.NewTimer(1200 * time.Millisecond)
	defer timer.Stop()
	<-timer.C
	if f.calls.Load() != calls {
		t.Fatal("disabled schedule continued source HTTP work")
	}
	worker.Shutdown()
	saveSchedule(t, f, true, "1s")
	scheduleEntry(t, f, "@every 1s")
	if err := f.stop(f.ctx); err != nil {
		t.Fatal(err)
	}
	scheduleEntry(t, f, "")
	queries := f.queries.Count.Load()
	time.Sleep(150 * time.Millisecond)
	if f.queries.Count.Load() != queries {
		t.Fatal("scheduler continued reading configuration after module shutdown")
	}
}

func TestEngineScheduleQueuedTickSkipsDisabledButManualStillRuns(t *testing.T) {
	f := newScheduledRuntime(t, 1, good, time.Second)
	f.ctx = t.Context()
	saveSchedule(t, f, true, "1s")
	scheduleEntry(t, f, "@every 1s")
	tick := scheduledTask(t, f, asynq.TaskStatePending, "", 2*time.Second)
	saveSchedule(t, f, false, "1s")
	scheduleEntry(t, f, "")
	manual := accepted(t, request(t, f, "/admin/pricing/engine/runs", "", auth.Create))
	startWorker(t, f, time.Second)
	info := await(t, f, engineruns.Response{TaskID: tick.ID, Queue: tick.Queue}, asynq.TaskStateCompleted)
	var summary tasks.Result
	if err := json.Unmarshal(info.Result, &summary); err != nil || summary.Fetchers != 0 {
		t.Fatal("queued tick ignored disabled setting")
	}
	await(t, f, manual, asynq.TaskStateCompleted)
	if f.calls.Load() != 1 {
		t.Fatal("disabled scheduled work or enabled manual work used incorrect gate")
	}
	quotes, err := f.store.GetQuotesBySymbolCode(context.Background(), f.symbol)
	if err != nil || len(quotes) != 1 || quotes[0].RunID != manual.TaskID {
		t.Fatal("manual request did not persist independently of scheduling")
	}
}
