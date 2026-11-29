//go:build integration

package integration_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	calculatorruns "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/runs"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/tasks"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestCalculatorRunSingleQueuesIdentityAndUsesCurrentConfiguration(t *testing.T) {
	f := newRuntime(t, 1)
	receipt := accepted(t, request(t, f, path(f.ids[0]), "", auth.Create))
	if f.queries.Count.Load() != 0 || f.cacheCounter.Single.Load() != 0 || f.cacheCounter.Pipelines.Load() != 0 {
		t.Fatal("submission calculated or read pricing inputs")
	}
	pending := await(t, f, receipt, asynq.TaskStatePending)
	var payload map[string]int64
	if json.Unmarshal(pending.Payload, &payload) != nil || len(payload) != 1 || payload["asset_id"] != f.ids[0] || pending.Type != calculatorqueue.TypeSingle || pending.Timeout != f.config.Timeout || pending.Retention != f.config.Retention || pending.MaxRetry != 0 {
		t.Fatal("task contained configuration or lost explicit queue policy")
	}
	// Configurations and rate values are loaded at execution, not acceptance.
	if _, err := f.pool.Exec(f.ctx, "UPDATE symbol_conversions SET multiplier='2'"); err != nil {
		t.Fatal(err)
	}
	cached, err := f.prices.GetPrice(f.ctx, f.rateCode)
	if err != nil {
		t.Fatal(err)
	}
	rate := int64(200000)
	cached.Amounts.Price = &rate
	if err := f.prices.Save(f.ctx, *cached); err != nil {
		t.Fatal(err)
	}
	f.queries.Count.Store(0)
	f.cacheCounter.Reset()
	worker := startWorker(t, f, f.mux, time.Second)
	completed := await(t, f, receipt, asynq.TaskStateCompleted)
	worker.Shutdown()
	var summary tasks.Result
	if json.Unmarshal(completed.Result, &summary) != nil || summary.Assets != 1 || summary.Priced != 1 || summary.Errors != 0 || summary.Unavailable != 0 {
		t.Fatalf("summary: %s", completed.Result)
	}
	if f.queries.Count.Load() != 2 || f.cacheCounter.Single.Load() != 2 || f.cacheCounter.Pipelines.Load() != 3 || f.cacheCounter.Transactions.Load() != 2 {
		t.Fatal("single worker used unexpected SQL/cache dispatches")
	}
	price, err := f.prices.GetPrice(f.ctx, f.codes[0])
	if err != nil || price == nil || price.RunID != receipt.TaskID || *price.Amounts.Price != 404000 || *price.Amounts.BuyPrice != 0 || *price.Amounts.SellPrice != 412000 || *price.Amounts.Fee != -4000 || price.Decisions[0].Conversion.Trace.ExchangeRate.Price != 200000 {
		t.Fatalf("worker did not persist current calculation: %+v, %v", price, err)
	}
	if strings.Contains(string(completed.Result), "source-value") || strings.Contains(string(completed.Result), "404000") {
		t.Fatal("task result leaked prices or source data")
	}
}

func TestCalculatorRunCollectionsKeepConstantStorageDispatches(t *testing.T) {
	f := newRuntime(t, 100)
	worker := startWorker(t, f, f.mux, time.Second)
	for _, size := range []int{1, 10, 100} {
		ids := append([]int64{}, f.ids[:size]...)
		if size < 100 {
			ids = append(ids, f.ids[0])
		}
		body, _ := json.Marshal(calculatorruns.CollectionRequest{IDs: ids})
		f.queries.Count.Store(0)
		f.cacheCounter.Reset()
		receipt := accepted(t, request(t, f, "/admin/assets/batch/pricing/runs", string(body), auth.Create))
		completed := await(t, f, receipt, asynq.TaskStateCompleted)
		var payload calculatorqueue.CollectionPayload
		var summary tasks.Result
		if json.Unmarshal(completed.Payload, &payload) != nil || len(payload.AssetIDs) != size || completed.Type != calculatorqueue.TypeCollection ||
			json.Unmarshal(completed.Result, &summary) != nil || summary.Assets != size || summary.Priced != size {
			t.Fatalf("size %d: payload=%s result=%s", size, completed.Payload, completed.Result)
		}
		if f.queries.Count.Load() != 2 || f.cacheCounter.Single.Load() != 2 || f.cacheCounter.Pipelines.Load() != 3 || f.cacheCounter.Transactions.Load() != 2 {
			t.Fatalf("batch %d introduced per-asset storage I/O", size)
		}
	}
	worker.Shutdown()
}

func TestCalculatorRunActiveAndExplicitScopesAreIndependent(t *testing.T) {
	f := newRuntime(t, 3)
	active := accepted(t, request(t, f, "/admin/pricing/calculator/runs", "", auth.Create))
	// Current activity, including edits after acceptance, defines this scope.
	if _, err := f.pool.Exec(f.ctx, "UPDATE asset_pricing_settings SET is_active=false WHERE asset_id=$1", f.ids[0]); err != nil {
		t.Fatal(err)
	}
	explicit := accepted(t, request(t, f, path(f.ids[0]), "", auth.Create))
	worker := startWorker(t, f, f.mux, time.Second)
	a := await(t, f, active, asynq.TaskStateCompleted)
	s := await(t, f, explicit, asynq.TaskStateCompleted)
	worker.Shutdown()
	var many, one tasks.Result
	if json.Unmarshal(a.Result, &many) != nil || json.Unmarshal(s.Result, &one) != nil || a.Type != calculatorqueue.TypeActive || many.Assets != 2 || one.Assets != 1 || one.Priced != 1 {
		t.Fatal("manual identity was disabled by scheduler flag or active scope was stale")
	}
}

func TestCalculatorRunMixedOutcomesPreservePricesAndDiagnostics(t *testing.T) {
	f := newRuntime(t, 3)
	worker := startWorker(t, f, f.mux, time.Second)
	initial := accepted(t, request(t, f, "/admin/pricing/calculator/runs", "", auth.Create))
	await(t, f, initial, asynq.TaskStateCompleted)
	quotes, err := f.sources.GetQuotesBySymbolCode(f.ctx, f.codes[0]+"-s")
	if err != nil {
		t.Fatal(err)
	}
	quotes[0].Status = enginedomain.ExtractorMarketClosed
	encoded, err := json.Marshal(quotes[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := f.sources.Client.HSet(f.ctx, "pricing:engine:quotes:"+quotes[0].SymbolCode, quotes[0].ExtractorCode, encoded).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, "UPDATE asset_pricing_settings SET aggregation='invalid' WHERE asset_id=$1", f.ids[1]); err != nil {
		t.Fatal(err)
	}
	// This deliberate invalid SQL policy bypasses the public write boundary.
	if err := f.configurations.Forget(f.ctx); err != nil {
		t.Fatal(err)
	}
	receipt := accepted(t, request(t, f, "/admin/pricing/calculator/runs", "", auth.Create))
	info := await(t, f, receipt, asynq.TaskStateCompleted)
	worker.Shutdown()
	var result tasks.Result
	if json.Unmarshal(info.Result, &result) != nil || result.Assets != 3 || result.Priced != 1 || result.Unavailable != 1 || result.Errors != 1 {
		t.Fatalf("business outcomes were hidden or retried: %s", info.Result)
	}
	prices, err := f.prices.GetPrices(f.ctx, f.codes)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := f.prices.GetLatestRuns(f.ctx, f.codes)
	if err != nil {
		t.Fatal(err)
	}
	if prices[f.codes[0]].RunID != initial.TaskID || prices[f.codes[1]].RunID != initial.TaskID || prices[f.codes[2]].RunID != receipt.TaskID ||
		runs[f.codes[0]].Status != domain.StatusUnavailable || runs[f.codes[1]].Status != domain.StatusError || runs[f.codes[0]].RunID != receipt.TaskID {
		t.Fatal("unavailable/error outcomes destroyed previous prices or dropped latest diagnostics")
	}
}

func TestCalculatorRunTerminalAndCacheFailuresAreObservable(t *testing.T) {
	f := newRuntime(t, 1)
	receipts := []calculatorruns.Response{accepted(t, request(t, f, path(999999), "", auth.Create))}
	malformed := []struct{ kind, body string }{
		{calculatorqueue.TypeSingle, `{"asset_id":1,"secret":"must-not-leak"}`},
		{calculatorqueue.TypeSingle, `null`},
		{calculatorqueue.TypeCollection, `{"asset_ids":[-1]}`},
		{calculatorqueue.TypeCollection, `{"asset_ids":[]}`},
		{calculatorqueue.TypeActive, `{"secret":"must-not-leak"}`},
	}
	for _, payload := range malformed {
		info, err := f.queue.Enqueue(asynq.NewTask(payload.kind, []byte(payload.body)), asynq.Queue(f.config.Queue), asynq.MaxRetry(3), asynq.Retention(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		receipts = append(receipts, calculatorruns.Response{TaskID: info.ID, Queue: info.Queue})
	}
	worker := startWorker(t, f, f.mux, time.Second)
	for _, receipt := range receipts {
		info := await(t, f, receipt, asynq.TaskStateArchived)
		if info.LastErr == "" || strings.Contains(info.LastErr, "must-not-leak") || info.Retried != 0 || len(info.Result) != 0 {
			t.Fatal("terminal failure leaked data, retried or claimed completion")
		}
	}
	// A native cache I/O error is a job failure, rather than a stored unavailable
	// calculation. Corrupt only this test's source key, never shared global hashes.
	key := "pricing:engine:quotes:" + f.codes[0] + "-s"
	if err := f.sources.Client.Del(f.ctx, key).Err(); err != nil {
		t.Fatal(err)
	}
	if err := f.sources.Client.Set(f.ctx, key, "wrong-type", 0).Err(); err != nil {
		t.Fatal(err)
	}
	receipt := accepted(t, request(t, f, path(f.ids[0]), "", auth.Create))
	info := await(t, f, receipt, asynq.TaskStateArchived)
	worker.Shutdown()
	if info.LastErr != "calculator execution failed" || len(info.Result) != 0 {
		t.Fatalf("native cache error was hidden or leaked: %s", info.LastErr)
	}
	if value, err := f.prices.GetPrice(f.ctx, f.codes[0]); err != nil || value != nil {
		t.Fatal("failed read created a price", err)
	}
}

func TestCalculatorRunCollectionWorkerRejectsOversizedDirectPayload(t *testing.T) {
	f := newRuntime(t, 1)
	payload, _ := json.Marshal(calculatorqueue.CollectionPayload{AssetIDs: make([]int64, 101)})
	info, err := f.queue.Enqueue(asynq.NewTask(calculatorqueue.TypeCollection, payload), asynq.Queue(f.config.Queue), asynq.MaxRetry(3), asynq.Retention(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	worker := startWorker(t, f, f.mux, time.Second)
	result := await(t, f, calculatorruns.Response{TaskID: info.ID, Queue: info.Queue}, asynq.TaskStateArchived)
	worker.Shutdown()
	if result.Retried != 0 || f.queries.Count.Load() != 0 || f.cacheCounter.Pipelines.Load() != 0 {
		t.Fatal("oversized direct queue payload performed work")
	}
}
