//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/pipelines"
	calculatorruns "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/runs"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
	configurationstore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/tasks"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/redis"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

type blockingQuotes struct {
	enginestore.Repository
	block   atomic.Bool
	entered chan struct{}
}

func (b *blockingQuotes) GetQuotesBySymbolCodes(ctx context.Context, codes []string) (map[string][]enginedomain.Quote, error) {
	if b.block.Load() {
		select {
		case b.entered <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return b.Repository.GetQuotesBySymbolCodes(ctx, codes)
}

func TestCalculatorRunShutdownRequeuesWithoutReplacingPrice(t *testing.T) {
	f := newRuntime(t, 1)
	source := &blockingQuotes{Repository: f.sources, entered: make(chan struct{}, 1)}
	pipeline := pipelines.Single{Configurations: configurationstore.Repository{DB: f.pool}, Quotes: source, Store: f.prices}
	mux := asynq.NewServeMux()
	mux.Handle(calculatorqueue.TypeSingle, tasks.SingleHandler{Pipeline: pipeline, Events: calculatorqueue.Client{Queue: f.queue, QueueName: f.config.Queue, Timeout: f.config.Timeout, Retention: f.config.Retention, MaxRetry: f.config.MaxRetry}})
	initial := accepted(t, request(t, f, path(f.ids[0]), "", auth.Create))
	worker := startWorker(t, f, mux, 50*time.Millisecond)
	await(t, f, initial, asynq.TaskStateCompleted)
	source.block.Store(true)
	interrupted := accepted(t, request(t, f, path(f.ids[0]), "", auth.Create))
	select {
	case <-source.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not reach cached-input phase")
	}
	if f.pool.Stat().AcquiredConns() != 0 {
		t.Fatal("configuration phase retained SQL connection")
	}
	worker.Shutdown()
	await(t, f, interrupted, asynq.TaskStatePending)
	price, err := f.prices.GetPrice(f.ctx, f.codes[0])
	if err != nil || price.RunID != initial.TaskID {
		t.Fatal("interrupted task replaced successful price", err)
	}
	source.block.Store(false)
	recovered := startWorker(t, f, mux, time.Second)
	await(t, f, interrupted, asynq.TaskStateCompleted)
	recovered.Shutdown()
	price, err = f.prices.GetPrice(f.ctx, f.codes[0])
	if err != nil || price.RunID != interrupted.TaskID {
		t.Fatal("recovered native task did not calculate", err)
	}
}

func TestCalculatorRunNativeTimeoutPreservesPrice(t *testing.T) {
	f := newRuntime(t, 1)
	source := &blockingQuotes{Repository: f.sources, entered: make(chan struct{}, 1)}
	pipeline := pipelines.Single{Configurations: configurationstore.Repository{DB: f.pool}, Quotes: source, Store: f.prices}
	mux := asynq.NewServeMux()
	mux.Handle(calculatorqueue.TypeSingle, tasks.SingleHandler{Pipeline: pipeline, Events: calculatorqueue.Client{Queue: f.queue, QueueName: f.config.Queue, Timeout: f.config.Timeout, Retention: f.config.Retention, MaxRetry: f.config.MaxRetry}})
	worker := startWorker(t, f, mux, time.Second)
	initial := accepted(t, request(t, f, path(f.ids[0]), "", auth.Create))
	await(t, f, initial, asynq.TaskStateCompleted)
	source.block.Store(true)
	payload, _ := json.Marshal(calculatorqueue.SinglePayload{AssetID: f.ids[0]})
	info, err := f.queue.Enqueue(asynq.NewTask(calculatorqueue.TypeSingle, payload), asynq.Queue(f.config.Queue), asynq.Timeout(time.Second), asynq.MaxRetry(0), asynq.Retention(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	receipt := calculatorruns.Response{TaskID: info.ID, Queue: info.Queue}
	archived := await(t, f, receipt, asynq.TaskStateArchived)
	worker.Shutdown()
	if archived.LastErr == "" || len(archived.Result) != 0 {
		t.Fatal("timed-out task claimed completion")
	}
	price, err := f.prices.GetPrice(f.ctx, f.codes[0])
	latest, readErr := f.prices.GetLatestRun(f.ctx, f.codes[0])
	if err != nil || readErr != nil || price.RunID != initial.TaskID || latest.RunID != initial.TaskID {
		t.Fatal("timeout changed the saved price or completed attempt", err, readErr)
	}
}
