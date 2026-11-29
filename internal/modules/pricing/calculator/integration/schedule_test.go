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

	calculatorruns "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/runs"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/tasks"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/commands"
	settingsservices "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/services"
	settingshttp "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/httpapi"
	settingspg "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/infra/postgres"
	groupspg "github.com/PapilioVPN/price-api/internal/modules/sources/groups/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func mountSettings(f *runtime) {
	service := settingsservices.AssetSingle{Repository: settingspg.AssetRepository{DB: f.pool}, Groups: groupspg.Repository{DB: f.pool}}
	settingshttp.RegisterRoutes(f.router, settingshttp.Single{},
		settingshttp.AssetSingle{Service: service, Changes: commands.Asset{Settings: service, Schedule: f.schedule, Configurations: f.configurations}, MaxBodyBytes: 4096, MaxGroups: 100},
		settingshttp.AssetCollection{}, []byte(signingKey), pricingScope, time.Second)
}

func changeSchedule(t *testing.T, f *runtime, id int64, enabled bool, interval, aggregation string, status int) {
	t.Helper()
	body := fmt.Sprintf(`{"is_active":%t,"interval":%q,"aggregation":%q,"group_priorities":[{"group_code":%q,"priority":1}]}`, enabled, interval, aggregation, f.prefix+"-g")
	req := httptest.NewRequest("PUT", fmt.Sprintf("/admin/assets/%d/pricing-settings", id), strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token(t, pricingScope, auth.Update))
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	if w.Code != status {
		t.Fatalf("settings update: %d %s", w.Code, w.Body.String())
	}
}

func entries(t *testing.T, f *runtime, specs map[int64]string) map[int64]*asynq.SchedulerEntry {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		values, err := f.inspector.SchedulerEntries()
		if err != nil {
			t.Fatal(err)
		}
		found := make(map[int64]*asynq.SchedulerEntry)
		for _, value := range values {
			for _, option := range value.Opts {
				if option.Type() != asynq.QueueOpt || option.Value() != f.config.Queue || value.Task.Type() != calculatorqueue.TypeScheduled {
					continue
				}
				var payload calculatorqueue.SinglePayload
				if err := json.Unmarshal(value.Task.Payload(), &payload); err != nil || found[payload.AssetID] != nil {
					t.Fatal("invalid or duplicate asset schedule", err)
				}
				found[payload.AssetID] = value
			}
		}
		match := len(found) == len(specs)
		for id, spec := range specs {
			if found[id] == nil || found[id].Spec != spec {
				match = false
			}
		}
		if match {
			return found
		}
		if time.Now().After(deadline) {
			t.Fatalf("asset schedules did not become %+v, got %+v", specs, found)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func scheduled(t *testing.T, f *runtime, state asynq.TaskState, previous string) *asynq.TaskInfo {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		var values []*asynq.TaskInfo
		var err error
		if state == asynq.TaskStatePending {
			values, err = f.inspector.ListPendingTasks(f.config.Queue)
		} else {
			values, err = f.inspector.ListCompletedTasks(f.config.Queue)
		}
		if err != nil && !errors.Is(err, asynq.ErrQueueNotFound) {
			t.Fatal(err)
		}
		for _, value := range values {
			if value.Type == calculatorqueue.TypeScheduled && value.ID != previous {
				return value
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("native scheduled task did not reach requested state")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestCalculatorScheduleChangesOnlySelectedAssetThroughAPI(t *testing.T) {
	f := newRuntime(t, 2)
	f.ctx = t.Context()
	mountSettings(f)
	changeSchedule(t, f, f.ids[0], true, "1h", "mean", 200)
	changeSchedule(t, f, f.ids[1], true, "2h", "mean", 200)
	specs := map[int64]string{f.ids[0]: "@every 1h0m0s", f.ids[1]: "@every 2h0m0s"}
	first := entries(t, f, specs)
	f.queries.Count.Store(0)
	time.Sleep(1200 * time.Millisecond)
	if f.queries.Count.Load() != 0 {
		t.Fatal("scheduler polled SQL without a configuration change")
	}
	changeSchedule(t, f, f.ids[0], true, "3h", "mean", 200)
	if f.queries.Count.Load() != 2 {
		t.Fatal("reschedule reread configuration instead of using the committed write result")
	}
	specs[f.ids[0]] = "@every 3h0m0s"
	changed := entries(t, f, specs)
	if changed[f.ids[0]].ID == first[f.ids[0]].ID || changed[f.ids[1]].ID != first[f.ids[1]].ID {
		t.Fatal("reschedule did not isolate the changed asset")
	}
	changeSchedule(t, f, f.ids[0], true, "3h", "median", 200)
	changeSchedule(t, f, f.ids[0], true, "1.5s", "median", 400)
	changeSchedule(t, f, f.ids[1]+1000000, true, "1h", "mean", 404)
	if entries(t, f, specs)[f.ids[0]].ID != changed[f.ids[0]].ID {
		t.Fatal("unchanged interval or invalid input reset a valid clock")
	}
	changeSchedule(t, f, f.ids[0], false, "3h", "median", 200)
	delete(specs, f.ids[0])
	entries(t, f, specs)
	req := httptest.NewRequest("DELETE", fmt.Sprintf("/admin/assets/%d/pricing-settings", f.ids[1]), nil)
	req.Header.Set("Authorization", "Bearer "+token(t, pricingScope, auth.Delete))
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatal("settings removal failed", w.Body.String())
	}
	entries(t, f, nil)
}

func TestCalculatorScheduleSurvivesCatalogActivityAndRemovesDeletedOwner(t *testing.T) {
	f := newRuntime(t, 1)
	f.ctx = t.Context()
	mountSettings(f)
	if _, err := f.pool.Exec(f.ctx, "UPDATE assets SET is_active=false WHERE id=$1", f.ids[0]); err != nil {
		t.Fatal(err)
	}
	changeSchedule(t, f, f.ids[0], true, "1s", "mean", 200)
	specs := map[int64]string{f.ids[0]: "@every 1s"}
	firstEntry := entries(t, f, specs)[f.ids[0]]
	startWorker(t, f, f.mux, time.Second)
	first := scheduled(t, f, asynq.TaskStateCompleted, "")
	var summary tasks.Result
	if err := json.Unmarshal(first.Result, &summary); err != nil || summary.Assets != 0 {
		t.Fatal("inactive catalog asset was calculated", err)
	}
	price, err := f.prices.GetPrice(f.ctx, f.codes[0])
	if err != nil || price != nil || entries(t, f, specs)[f.ids[0]].ID != firstEntry.ID {
		t.Fatal("temporary inactivity wrote a price or lost the enabled schedule", err)
	}
	if _, err := f.pool.Exec(f.ctx, "UPDATE assets SET is_active=true WHERE id=$1", f.ids[0]); err != nil {
		t.Fatal(err)
	}
	second := scheduled(t, f, asynq.TaskStateCompleted, first.ID)
	price, err = f.prices.GetPrice(f.ctx, f.codes[0])
	if err != nil || price == nil || price.RunID != second.ID {
		t.Fatal("reactivated asset did not resume through its existing schedule", err)
	}
	if _, err := f.pool.Exec(f.ctx, "DELETE FROM assets WHERE id=$1", f.ids[0]); err != nil {
		t.Fatal(err)
	}
	if err := f.configurations.Forget(f.ctx); err != nil {
		t.Fatal(err)
	}
	entries(t, f, nil)
}

func TestCalculatorScheduledWorkerUsesCachedQuotesAndSkipsDisabledPendingTick(t *testing.T) {
	f := newRuntime(t, 1)
	f.ctx = t.Context()
	mountSettings(f)
	changeSchedule(t, f, f.ids[0], true, "1s", "mean", 200)
	entries(t, f, map[int64]string{f.ids[0]: "@every 1s"})
	worker := startWorker(t, f, f.mux, time.Second)
	first := scheduled(t, f, asynq.TaskStateCompleted, "")
	price, err := f.prices.GetPrice(f.ctx, f.codes[0])
	if err != nil || price == nil || price.RunID != first.ID || *price.Amounts.Price != 101000 || *price.Amounts.BuyPrice != 0 || *price.Amounts.SellPrice != 103000 || *price.Amounts.Fee != -1000 {
		t.Fatal("scheduled calculation did not preserve cached inputs and final code/amounts", err)
	}
	if first.Timeout != f.config.Timeout || first.Retention != f.config.Retention || first.MaxRetry != f.config.MaxRetry {
		t.Fatal("scheduled task ignored configured execution policy")
	}
	worker.Shutdown()
	tick := scheduled(t, f, asynq.TaskStatePending, "")
	changeSchedule(t, f, f.ids[0], false, "1s", "mean", 200)
	entries(t, f, nil)
	manual := accepted(t, request(t, f, path(f.ids[0]), "", auth.Create))
	f.cacheCounter.Reset()
	startWorker(t, f, f.mux, time.Second)
	info := await(t, f, calculatorruns.Response{TaskID: tick.ID, Queue: tick.Queue}, asynq.TaskStateCompleted)
	var summary tasks.Result
	if err := json.Unmarshal(info.Result, &summary); err != nil || summary.Assets != 0 {
		t.Fatal("queued disabled tick was executed", err)
	}
	await(t, f, manual, asynq.TaskStateCompleted)
	price, err = f.prices.GetPrice(f.ctx, f.codes[0])
	if err != nil || price == nil || price.RunID != manual.TaskID || f.cacheCounter.Transactions.Load() != 2 {
		t.Fatal("manual execution was gated or disabled tick wrote over a price", err)
	}
}

func TestCalculatorStartupLoadsAllSchedulesWithOneQueryAndStopsWithoutPolling(t *testing.T) {
	for _, size := range []int{1, 10, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			f := newRuntime(t, size)
			f.ctx = t.Context()
			if err := f.stop(f.ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := f.pool.Exec(f.ctx, `UPDATE asset_pricing_settings SET interval_ns=$1`, int64(time.Hour)); err != nil {
				t.Fatal(err)
			}
			f.queries.Count.Store(0)
			startModule(t, f)
			if f.queries.Count.Load() != 1 || f.pool.Stat().AcquiredConns() != 0 {
				t.Fatal("startup used per-asset reads or retained a SQL connection")
			}
			specs := make(map[int64]string, size)
			for _, id := range f.ids {
				specs[id] = "@every 1h0m0s"
			}
			entries(t, f, specs)
			if err := f.stop(context.Background()); err != nil {
				t.Fatal(err)
			}
			entries(t, f, nil)
			time.Sleep(150 * time.Millisecond)
			if f.queries.Count.Load() != 1 {
				t.Fatal("configuration was polled after startup or shutdown")
			}
		})
	}
}
