//go:build integration

package integration_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	bubbleruns "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/httpapi/runs"
	bubblequeue "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/asynq"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/tasks"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

const runBatchPath = "/admin/bubbles/batch/pricing/runs"
const runAllPath = "/admin/pricing/bubbles/runs"

func TestBubbleRunSingleLoadsCurrentInputsAndKeepsTrace(t *testing.T) {
	f := newRunRuntime(t, 1)
	receipt := acceptedRun(t, postRun(t, f, runPath(f.codes[0]), "", auth.Create))
	if f.queries.Count.Load() != 0 || f.cache.Single.Load() != 0 || f.cache.Pipelines.Load() != 0 {
		t.Fatal("submission read configuration or prices")
	}
	pending := awaitRun(t, f, receipt, asynq.TaskStatePending)
	var payload map[string]string
	if json.Unmarshal(pending.Payload, &payload) != nil || len(payload) != 1 || payload["bubble_code"] != f.codes[0] ||
		pending.Type != bubblequeue.TypeSingle || pending.Timeout != f.config.Timeout || pending.Retention != f.config.Retention || pending.MaxRetry != 0 {
		t.Fatal("task contained configuration or lost queue policy")
	}
	if _, err := f.pool.Exec(f.ctx, "UPDATE symbol_conversions SET multiplier='2'"); err != nil {
		t.Fatal(err)
	}
	rate, err := f.prices.GetPrice(f.ctx, f.rateCode)
	if err != nil {
		t.Fatal(err)
	}
	changed := int64(200000)
	rate.Amounts.Price = &changed
	if err := f.prices.Save(f.ctx, *rate); err != nil {
		t.Fatal(err)
	}
	f.queries.Count.Store(0)
	f.cache.Reset()
	worker := startRunWorker(t, f, f.mux, time.Second)
	completed := awaitRun(t, f, receipt, asynq.TaskStateCompleted)
	worker.Shutdown()
	var summary tasks.Result
	if json.Unmarshal(completed.Result, &summary) != nil || summary.Bubbles != 1 || summary.Priced != 1 || summary.Errors != 0 || summary.Unavailable != 0 {
		t.Fatalf("summary: %s", completed.Result)
	}
	assertRunCounts(t, f)
	price, err := f.store.GetPrice(f.ctx, f.codes[0])
	if err != nil || price == nil || price.RunID != receipt.TaskID || *price.Price != -204000 ||
		*price.Reference.Amounts.Price != 404000 || *price.Reference.Amounts.BuyPrice != 0 || *price.Reference.Amounts.Fee != -4000 ||
		price.Reference.Decisions[0].Conversion.Trace.ExchangeRate.Price != 200000 || *price.Asset.Amounts.Fee != 20 {
		t.Fatalf("current conversion/rate or inputs lost: %+v %v", price, err)
	}
	if strings.Contains(string(completed.Result), "bubble-source-value") || strings.Contains(string(completed.Result), "204000") {
		t.Fatal("task metadata contains source data or prices")
	}
}

func assertRunCounts(t *testing.T, f *runRuntime) {
	t.Helper()
	if f.queries.Count.Load() != 2 || f.cache.Single.Load() != 1 || f.cache.Pipelines.Load() != 2 || f.cache.Transactions.Load() != 1 {
		t.Fatalf("SQL=%d Redis singles=%d pipelines=%d transactions=%d", f.queries.Count.Load(), f.cache.Single.Load(), f.cache.Pipelines.Load(), f.cache.Transactions.Load())
	}
}

func TestBubbleRunNativeCollectionsAndCurrentActiveSet(t *testing.T) {
	f := newRunRuntime(t, 123)
	worker := startRunWorker(t, f, f.mux, time.Second)
	for _, size := range []int{1, 10, 100} {
		codes := append([]string{}, f.codes[:size]...)
		if size < 100 {
			codes = append(codes, codes[0])
		}
		body, _ := json.Marshal(bubbleruns.CollectionRequest{Codes: codes})
		f.queries.Count.Store(0)
		f.cache.Reset()
		receipt := acceptedRun(t, postRun(t, f, runBatchPath, string(body), auth.Create))
		info := awaitRun(t, f, receipt, asynq.TaskStateCompleted)
		var payload bubblequeue.CollectionPayload
		var summary tasks.Result
		if json.Unmarshal(info.Payload, &payload) != nil || len(payload.BubbleCodes) != size || info.Type != bubblequeue.TypeCollection ||
			json.Unmarshal(info.Result, &summary) != nil || summary.Bubbles != size || summary.Priced != size {
			t.Fatalf("size %d payload=%s result=%s", size, info.Payload, info.Result)
		}
		assertRunCounts(t, f)
	}
	worker.Shutdown()
	receipt := acceptedRun(t, postRun(t, f, runAllPath, "", auth.Create))
	// Activity is read at execution, including an edit after acceptance.
	if _, err := f.pool.Exec(f.ctx, "UPDATE bubbles SET is_active=false WHERE code=$1", f.codes[0]); err != nil {
		t.Fatal(err)
	}
	worker = startRunWorker(t, f, f.mux, time.Second)
	info := awaitRun(t, f, receipt, asynq.TaskStateCompleted)
	worker.Shutdown()
	var summary tasks.Result
	if json.Unmarshal(info.Result, &summary) != nil || summary.Bubbles != 122 || summary.Priced != 122 || info.Type != bubblequeue.TypeActive {
		t.Fatalf("complete current active set: %s", info.Result)
	}
}

func TestBubbleRunMixedOutcomesPreserveLastPrices(t *testing.T) {
	f := newRunRuntime(t, 3)
	worker := startRunWorker(t, f, f.mux, time.Second)
	initial := acceptedRun(t, postRun(t, f, runAllPath, "", auth.Create))
	awaitRun(t, f, initial, asynq.TaskStateCompleted)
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
	if _, err := f.pool.Exec(f.ctx, "UPDATE bubble_pricing_settings SET aggregation='invalid' WHERE bubble_code=$1", f.codes[1]); err != nil {
		t.Fatal(err)
	}
	receipt := acceptedRun(t, postRun(t, f, runAllPath, "", auth.Create))
	info := awaitRun(t, f, receipt, asynq.TaskStateCompleted)
	worker.Shutdown()
	var summary tasks.Result
	if json.Unmarshal(info.Result, &summary) != nil || summary.Bubbles != 3 || summary.Priced != 1 || summary.Unavailable != 1 || summary.Errors != 1 {
		t.Fatalf("business outcomes were hidden/retried: %s", info.Result)
	}
	prices, err := f.store.GetPrices(f.ctx, f.codes)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := f.store.GetLatestRuns(f.ctx, f.codes)
	if err != nil || prices[f.codes[0]].RunID != initial.TaskID || prices[f.codes[1]].RunID != initial.TaskID ||
		prices[f.codes[2]].RunID != receipt.TaskID || runs[f.codes[0]].Status != domain.StatusUnavailable || runs[f.codes[1]].Status != domain.StatusError {
		t.Fatal("last successful price or latest attempt was lost", err)
	}
}

func TestBubbleRunTerminalAndNativeReadFailuresAreObservable(t *testing.T) {
	f := newRunRuntime(t, 1)
	receipts := []bubbleruns.Response{acceptedRun(t, postRun(t, f, runPath("missing"), "", auth.Create))}
	oversized, _ := json.Marshal(bubblequeue.CollectionPayload{BubbleCodes: strings.Fields(strings.Repeat("x ", 101))})
	for _, payload := range []struct{ kind, body string }{
		{bubblequeue.TypeSingle, `null`},
		{bubblequeue.TypeSingle, `{"bubble_code":"` + strings.Repeat("x", 56) + `"}`},
		{bubblequeue.TypeSingle, `{"bubble_code":"x","secret":"must-not-leak"}`},
		{bubblequeue.TypeCollection, `{"bubble_codes":[""]}`},
		{bubblequeue.TypeCollection, `{"bubble_codes":[]}`},
		{bubblequeue.TypeCollection, string(oversized)},
		{bubblequeue.TypeActive, `{"secret":"must-not-leak"}`},
	} {
		info, err := f.queue.Enqueue(asynq.NewTask(payload.kind, []byte(payload.body)), asynq.Queue(f.config.Queue), asynq.MaxRetry(3), asynq.Retention(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		receipts = append(receipts, bubbleruns.Response{TaskID: info.ID, Queue: info.Queue})
	}
	worker := startRunWorker(t, f, f.mux, time.Second)
	for _, receipt := range receipts {
		info := awaitRun(t, f, receipt, asynq.TaskStateArchived)
		if info.Retried != 0 || info.LastErr == "" || strings.Contains(info.LastErr, "must-not-leak") || len(info.Result) != 0 {
			t.Fatal("terminal task retried, leaked data or claimed completion")
		}
	}
	if f.queries.Count.Load() != 1 {
		t.Fatal("invalid direct task payload reached SQL")
	}
	key := "pricing:engine:quotes:" + f.codes[0] + "-s"
	if err := f.sources.Client.Del(f.ctx, key).Err(); err != nil {
		t.Fatal(err)
	}
	if err := f.sources.Client.Set(f.ctx, key, "wrong-type", 0).Err(); err != nil {
		t.Fatal(err)
	}
	receipt := acceptedRun(t, postRun(t, f, runPath(f.codes[0]), "", auth.Create))
	info := awaitRun(t, f, receipt, asynq.TaskStateArchived)
	worker.Shutdown()
	if info.LastErr != "bubbles execution failed" || len(info.Result) != 0 {
		t.Fatal("native cache error was hidden or leaked", info.LastErr)
	}
	if value, err := f.store.GetLatestRun(f.ctx, f.codes[0]); err != nil || value != nil {
		t.Fatal("failed read created a completed attempt", err)
	}
}
