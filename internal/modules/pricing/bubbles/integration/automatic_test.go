//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	bubbledomain "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	bubblequeue "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/asynq"
	bubbletasks "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/tasks"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
	calculatortasks "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/tasks"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

func TestAutomaticBubbleFollowsSavedAssetPrices(t *testing.T) {
	for _, tc := range []struct {
		mode  string
		count int
	}{{"single", 1}, {"scheduled", 1}, {"batch", 1}, {"batch", 10}, {"batch", 100}, {"active", 123}} {
		t.Run(fmt.Sprintf("%s/%d", tc.mode, tc.count), func(t *testing.T) {
			f := newAutomaticRuntime(t, tc.count)
			run := enqueueAutomaticCalculator(t, f, tc.mode)
			calculatorWorker := startAutomaticWorker(t, f, f.calculatorConfig.Queue, f.mux)
			event, pending := automaticFollowup(t, f, run)
			calculatorWorker.Shutdown()
			if f.pool.Stat().AcquiredConns() != 0 {
				t.Fatal("calculator/event retained SQL connection")
			}
			if pending.Queue != f.config.Queue || pending.Timeout != f.config.Timeout || pending.MaxRetry != f.config.MaxRetry || pending.Retention != f.config.Retention {
				t.Fatal("automatic work lost bubble execution policy")
			}
			var payload map[string]json.RawMessage
			if err := json.Unmarshal(pending.Payload, &payload); err != nil || len(payload) != 1 || strings.Contains(string(pending.Payload), "200000") {
				t.Fatalf("work must contain code identities only: %s %v", pending.Payload, err)
			}
			if tc.mode == "single" || tc.mode == "scheduled" {
				if event.Type != calculatorqueue.TypePriceSaved || pending.Type != bubblequeue.TypeAutomaticSingle {
					t.Fatal("scalar event used batch execution")
				}
			} else if event.Type != calculatorqueue.TypePricesSaved || pending.Type != bubblequeue.TypeAutomaticCollection {
				t.Fatal("batch event became per-code scalar jobs")
			}
			expectedPrice := int64(99000)
			if tc.mode == "single" {
				rate, err := f.prices.GetPrice(f.ctx, f.rateCode)
				if err != nil {
					t.Fatal(err)
				}
				updatedRate := int64(200000)
				rate.Amounts.Price = &updatedRate
				if err := f.prices.Save(f.ctx, *rate); err != nil {
					t.Fatal(err)
				}
				expectedPrice = -2000
			}
			// A configuration edit after the event must be visible to the bubble worker.
			if _, err := f.pool.Exec(f.ctx, "UPDATE bubble_pricing_settings SET aggregation='max'"); err != nil {
				t.Fatal(err)
			}
			f.queries.Count.Store(0)
			f.cache.Reset()
			bubbleWorker := startAutomaticWorker(t, f, f.config.Queue, f.mux)
			completed := awaitAutomaticTask(t, f, f.config.Queue, pending.ID, asynq.TaskStateCompleted)
			bubbleWorker.Shutdown()
			var counts bubbletasks.Result
			if err := json.Unmarshal(completed.Result, &counts); err != nil || counts.Bubbles != tc.count || counts.Priced != tc.count {
				t.Fatalf("automatic result: %s %v", completed.Result, err)
			}
			if f.queries.Count.Load() != 2 || f.cache.Single.Load() != 1 || f.cache.Pipelines.Load() != 2 || f.cache.Transactions.Load() != 1 {
				t.Fatalf("automatic %d added per-code I/O: queries=%d single=%d pipelines=%d tx=%d", tc.count, f.queries.Count.Load(), f.cache.Single.Load(), f.cache.Pipelines.Load(), f.cache.Transactions.Load())
			}
			prices, err := f.store.GetPrices(f.ctx, f.codes)
			if err != nil {
				t.Fatal(err)
			}
			for _, code := range f.codes {
				p := prices[code]
				if p.Status != bubbledomain.StatusSuccess || p.RunID != pending.ID || p.Price == nil || *p.Price != expectedPrice || p.Asset.RunID != run.ID || p.Settings.Aggregation != "max" {
					t.Fatalf("bubble %s: %+v", code, p)
				}
			}
			info, err := f.inspector.GetQueueInfo(f.calculatorConfig.Queue)
			if err != nil || info.Pending != 0 || info.Archived != 0 || info.Completed != 3 {
				t.Fatalf("automatic bubble looped back to calculator: %+v %v", info, err)
			}
		})
	}
}

func TestAutomaticBubbleOnlyReceivesSuccessfulAssetCodes(t *testing.T) {
	f := newAutomaticRuntime(t, 3)
	for _, suffix := range []string{"-s", "-d"} {
		quotes, err := f.sources.GetQuotesBySymbolCode(f.ctx, f.codes[0]+suffix)
		if err != nil {
			t.Fatal(err)
		}
		q := quotes[0]
		q.Status = enginedomain.ExtractorMarketClosed
		q.Fields.Price = &enginedomain.FieldResult{Status: enginedomain.FieldMarketClosed}
		encoded, err := json.Marshal(q)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.sources.Client.HSet(f.ctx, "pricing:engine:quotes:"+q.SymbolCode, q.ExtractorCode, encoded).Err(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.pool.Exec(f.ctx, "UPDATE asset_pricing_settings SET aggregation='invalid' WHERE asset_id=$1", f.ids[1]); err != nil {
		t.Fatal(err)
	}
	old := int64(42)
	if err := f.store.SaveMany(f.ctx, []bubbledomain.Result{
		{RunID: "previous", BubbleCode: f.codes[0], Status: bubbledomain.StatusSuccess, Price: &old},
		{RunID: "previous", BubbleCode: f.codes[1], Status: bubbledomain.StatusSuccess, Price: &old},
	}); err != nil {
		t.Fatal(err)
	}
	run := enqueueAutomaticCalculator(t, f, "active")
	worker := startAutomaticWorker(t, f, f.calculatorConfig.Queue, f.mux)
	event, followup := automaticFollowup(t, f, run)
	worker.Shutdown()
	var codes calculatorqueue.PricesSavedPayload
	if err := json.Unmarshal(event.Payload, &codes); err != nil || len(codes.AssetCodes) != 1 || codes.AssetCodes[0] != f.codes[2] {
		t.Fatalf("failed assets leaked into event: %s %v", event.Payload, err)
	}
	info := awaitAutomaticTask(t, f, run.Queue, run.ID, asynq.TaskStateCompleted)
	var summary calculatortasks.Result
	if err := json.Unmarshal(info.Result, &summary); err != nil || summary.Priced != 1 || summary.Unavailable != 1 || summary.Errors != 1 {
		t.Fatalf("calculator outcomes: %s %v", info.Result, err)
	}
	bubbleWorker := startAutomaticWorker(t, f, f.config.Queue, f.mux)
	awaitAutomaticTask(t, f, f.config.Queue, followup.ID, asynq.TaskStateCompleted)
	bubbleWorker.Shutdown()
	prices, err := f.store.GetPrices(f.ctx, f.codes)
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range f.codes[:2] {
		if prices[code].RunID != "previous" || *prices[code].Price != 42 {
			t.Fatal("unsuccessful asset recalculated its bubble")
		}
	}
	if p := prices[f.codes[2]]; p.RunID != followup.ID || *p.Price != 99000 {
		t.Fatal("successful asset did not calculate its bubble")
	}
}

func TestAutomaticBubbleSkipsUnconfiguredAndInactiveDefinitions(t *testing.T) {
	for _, mode := range []string{"missing", "inactive", "all-unavailable"} {
		t.Run(mode, func(t *testing.T) {
			f := newAutomaticRuntime(t, 1)
			switch mode {
			case "missing":
				if _, err := f.pool.Exec(f.ctx, "DELETE FROM bubble_pricing_settings"); err != nil {
					t.Fatal(err)
				}
			case "inactive":
				if _, err := f.pool.Exec(f.ctx, "UPDATE bubbles SET is_active=false"); err != nil {
					t.Fatal(err)
				}
			case "all-unavailable":
				if _, err := f.pool.Exec(f.ctx, "UPDATE asset_pricing_settings SET group_priorities='[]'"); err != nil {
					t.Fatal(err)
				}
			}
			run := enqueueAutomaticCalculator(t, f, "single")
			worker := startAutomaticWorker(t, f, f.calculatorConfig.Queue, f.mux)
			if mode == "all-unavailable" {
				info := awaitAutomaticTask(t, f, run.Queue, run.ID, asynq.TaskStateCompleted)
				worker.Shutdown()
				var summary calculatortasks.Result
				if err := json.Unmarshal(info.Result, &summary); err != nil || summary.EventTaskID != "" || summary.Unavailable != 1 {
					t.Fatalf("unavailable published event: %s %v", info.Result, err)
				}
				queues, err := f.inspector.Queues()
				if err != nil {
					t.Fatal(err)
				}
				for _, name := range queues {
					if name == f.config.Queue {
						t.Fatal("unavailable asset queued bubble work")
					}
				}
				return
			}
			_, pending := automaticFollowup(t, f, run)
			worker.Shutdown()
			f.queries.Count.Store(0)
			f.cache.Reset()
			bubbleWorker := startAutomaticWorker(t, f, f.config.Queue, f.mux)
			info := awaitAutomaticTask(t, f, f.config.Queue, pending.ID, asynq.TaskStateCompleted)
			bubbleWorker.Shutdown()
			var summary bubbletasks.Result
			if err := json.Unmarshal(info.Result, &summary); err != nil || summary.Bubbles != 0 || f.queries.Count.Load() != 1 || f.cache.Single.Load() != 0 || f.cache.Pipelines.Load() != 0 {
				t.Fatalf("unconfigured/inactive skip: %s %v", info.Result, err)
			}
		})
	}
}

func TestAutomaticBubblePublicationAndPersistenceFailuresRemainVisible(t *testing.T) {
	for _, mode := range []string{"publication-single", "publication-batch", "persistence"} {
		t.Run(mode, func(t *testing.T) {
			f := newAutomaticRuntime(t, 2)
			operation := "single"
			if mode == "publication-batch" {
				operation = "batch"
			}
			run := enqueueAutomaticCalculator(t, f, operation)
			if strings.HasPrefix(mode, "publication-") {
				// Closing the native producer leaves the independently owned worker and
				// cache clients alive, so only publication fails after price persistence.
				if err := f.queue.Close(); err != nil {
					t.Fatal(err)
				}
			} else {
				// HSET of latest attempts fails while HSET of prices can still execute:
				// native Redis transactions do not roll back command execution errors.
				client := f.store.Client
				if err := client.Del(f.ctx, "pricing:calculator:runs").Err(); err != nil {
					t.Fatal(err)
				}
				if err := client.Set(f.ctx, "pricing:calculator:runs", "wrong-type", 0).Err(); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = client.Del(context.Background(), "pricing:calculator:runs").Err() })
			}
			worker := startAutomaticWorker(t, f, f.calculatorConfig.Queue, f.mux)
			info := awaitAutomaticTask(t, f, run.Queue, run.ID, asynq.TaskStateArchived)
			worker.Shutdown()
			expected := "calculator execution failed"
			if strings.HasPrefix(mode, "publication-") {
				expected = "prices stored; calculator success event could not be queued"
			}
			if info.LastErr != expected || info.Retried != 0 {
				t.Fatalf("failure hidden or leaked: %+v", info)
			}
			if strings.HasPrefix(mode, "publication-") {
				var summary calculatortasks.Result
				count := 1
				if mode == "publication-batch" {
					count = 2
				}
				if err := json.Unmarshal(info.Result, &summary); err != nil || summary.Assets != count || summary.Priced != count || summary.Unavailable != 0 || summary.Errors != 0 || summary.EventTaskID != "" || summary.DerivationEventTaskID != "" {
					t.Fatal("publication failure discarded committed price counts", string(info.Result), err)
				}
			} else if len(info.Result) != 0 {
				t.Fatal("failed persistence reported a completed result", string(info.Result))
			}
			price, err := f.prices.GetPrice(f.ctx, f.codes[0])
			if err != nil || price == nil || price.RunID != run.ID || *price.Amounts.Price != 200000 {
				t.Fatalf("saved price was lost: %+v %v", price, err)
			}
			tasks, err := f.inspector.ListPendingTasks(f.calculatorConfig.Queue)
			if err != nil || len(tasks) != 0 {
				t.Fatal("failure incorrectly published a success event", err)
			}
			queues, err := f.inspector.Queues()
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range queues {
				if name == f.config.Queue {
					t.Fatal("failed publication/persistence queued bubbles")
				}
			}
		})
	}
}

func TestAutomaticBubbleRejectsMalformedEventsAndWork(t *testing.T) {
	f := newAutomaticRuntime(t, 1)
	type request struct{ kind, payload, queue string }
	requests := []request{
		{calculatorqueue.TypePriceSaved, `null`, f.calculatorConfig.Queue},
		{calculatorqueue.TypePriceSaved, `{"asset_code":""}`, f.calculatorConfig.Queue},
		{calculatorqueue.TypePriceSaved, `{"asset_code":"GOLD","secret":"must-not-leak"}`, f.calculatorConfig.Queue},
		{calculatorqueue.TypePricesSaved, `{"asset_codes":[]}`, f.calculatorConfig.Queue},
		{calculatorqueue.TypePricesSaved, `{"asset_codes":[" "]}`, f.calculatorConfig.Queue},
		{bubblequeue.TypeAutomaticSingle, `{"bubble_code":"` + strings.Repeat("x", 56) + `"}`, f.config.Queue},
		{bubblequeue.TypeAutomaticCollection, `null`, f.config.Queue},
		{bubblequeue.TypeAutomaticCollection, `{"bubble_codes":[]}`, f.config.Queue},
		{bubblequeue.TypeAutomaticCollection, `{"bubble_codes":[" "]}`, f.config.Queue},
	}
	infos := make([]*asynq.TaskInfo, 0, len(requests))
	for _, request := range requests {
		info, err := f.queue.EnqueueContext(f.ctx, asynq.NewTask(request.kind, []byte(request.payload)), asynq.Queue(request.queue), asynq.MaxRetry(3), asynq.Retention(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		infos = append(infos, info)
	}
	calcWorker := startAutomaticWorker(t, f, f.calculatorConfig.Queue, f.mux)
	bubbleWorker := startAutomaticWorker(t, f, f.config.Queue, f.mux)
	for _, info := range infos {
		archived := awaitAutomaticTask(t, f, info.Queue, info.ID, asynq.TaskStateArchived)
		if archived.Retried != 0 || len(archived.Result) != 0 || strings.Contains(archived.LastErr, "must-not-leak") || archived.LastErr == "" {
			t.Fatalf("malformed automatic work was hidden or retried: %+v", archived)
		}
	}
	calcWorker.Shutdown()
	bubbleWorker.Shutdown()
	if f.queries.Count.Load() != 0 || f.cache.Single.Load() != 0 || f.cache.Pipelines.Load() != 0 {
		t.Fatal("malformed events/work performed configuration/cache I/O")
	}
}

func TestAutomaticBubbleRelayQueueFailurePreservesSavedPrices(t *testing.T) {
	f := newAutomaticRuntime(t, 1)
	broken := asynq.NewClient(f.options)
	_ = broken.Close()
	mux := asynq.NewServeMux()
	mux.Handle(calculatorqueue.TypePriceSaved, bubbletasks.PriceSavedHandler{Queue: bubblequeue.Client{Queue: broken, QueueName: f.config.Queue, Timeout: f.config.Timeout, Retention: f.config.Retention}})
	event, err := f.calculatorQueue.PublishPriceSaved(f.ctx, f.codes[0])
	if err != nil {
		t.Fatal(err)
	}
	worker := startAutomaticWorker(t, f, f.calculatorConfig.Queue, mux)
	info := awaitAutomaticTask(t, f, event.Queue, event.ID, asynq.TaskStateArchived)
	worker.Shutdown()
	if info.LastErr != "bubbles execution failed" || len(info.Result) != 0 || info.Retried != 0 {
		t.Fatalf("relay failure not observable: %+v", info)
	}
	if f.queries.Count.Load() != 0 || f.cache.Single.Load() != 0 || f.cache.Pipelines.Load() != 0 {
		t.Fatal("relay read business configuration or prices")
	}
	price, err := f.prices.GetPrice(f.ctx, f.codes[0])
	if err != nil || price == nil || price.RunID != "domestic" || *price.Amounts.Price != 200000 {
		t.Fatal("failed relay changed the saved price", err)
	}
}
