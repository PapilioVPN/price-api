//go:build integration

package asynq_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	enginequeue "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/asynq"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestScheduleReplacesOnlyChangedNativeEntry(t *testing.T) {
	_, client, _ := testutil.Redis(t)
	queue := "schedule-" + uuid.NewString()
	native := asynq.NewSchedulerFromRedisClient(client, &asynq.SchedulerOpts{HeartbeatInterval: time.Second})
	inspector := asynq.NewInspectorFromRedisClient(client)
	schedule := &enginequeue.Schedule{Scheduler: native, Policy: enginequeue.Client{QueueName: queue, Timeout: time.Second, Retention: time.Hour}}
	if err := native.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		native.Shutdown()
		if err := inspector.DeleteQueue(queue, true); err != nil && !errors.Is(err, asynq.ErrQueueNotFound) {
			t.Error(err)
		}
	})
	entry := func(spec string) *asynq.SchedulerEntry {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for {
			values, err := inspector.SchedulerEntries()
			if err != nil {
				t.Fatal(err)
			}
			var found *asynq.SchedulerEntry
			for _, value := range values {
				for _, option := range value.Opts {
					if option.Type() == asynq.QueueOpt && option.Value() == queue {
						if found != nil {
							t.Fatal("duplicate engine entries")
						}
						found = value
					}
				}
			}
			if spec == "" && found == nil || found != nil && found.Spec == spec {
				return found
			}
			if time.Now().After(deadline) {
				t.Fatalf("entry did not become %q", spec)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	value := settingsdomain.Settings{EngineEnabled: true, EngineInterval: time.Hour, MaxConcurrentFetches: 2}
	if err := schedule.Reschedule(value); err != nil {
		t.Fatal(err)
	}
	first := entry("@every 1h0m0s")
	value.MaxConcurrentFetches = 5
	if err := schedule.Reschedule(value); err != nil || entry("@every 1h0m0s").ID != first.ID {
		t.Fatal("unrelated settings restarted the clock", err)
	}
	value.EngineInterval = 1500 * time.Millisecond
	if err := schedule.Reschedule(value); !errors.Is(err, domain.ErrInvalidInput) || entry("@every 1h0m0s").ID != first.ID {
		t.Fatal("invalid interval removed a valid schedule", err)
	}
	value.EngineInterval = 2 * time.Hour
	if err := schedule.Reschedule(value); err != nil || entry("@every 2h0m0s").ID == first.ID {
		t.Fatal("changed interval did not replace the native entry", err)
	}
	value.EngineEnabled = false
	if err := schedule.Reschedule(value); err != nil || entry("") != nil {
		t.Fatal("disablement did not unregister immediately", err)
	}
	if err := schedule.Reschedule(value); err != nil {
		t.Fatal("repeated disablement is not idempotent", err)
	}
}
