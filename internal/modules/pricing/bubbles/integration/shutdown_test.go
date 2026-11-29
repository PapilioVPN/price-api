//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/pipelines"
	bubbleruns "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/httpapi/runs"
	bubblequeue "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/asynq"
	configurationstore "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/tasks"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/redis"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

type blockingBubbleQuotes struct {
	enginestore.Repository
	block   atomic.Bool
	entered chan struct{}
}

func (b *blockingBubbleQuotes) GetQuotesBySymbolCodes(ctx context.Context, codes []string) (map[string][]enginedomain.Quote, error) {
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

func TestBubbleRunShutdownRequeuesAndTimeoutPreservesPrice(t *testing.T) {
	f := newRunRuntime(t, 1)
	source := &blockingBubbleQuotes{Repository: f.sources, entered: make(chan struct{}, 1)}
	pipeline := pipelines.Single{Configurations: configurationstore.Configurations{DB: f.pool}, Quotes: source, Prices: f.prices, Store: f.store}
	mux := asynq.NewServeMux()
	mux.Handle(bubblequeue.TypeSingle, tasks.SingleHandler{Pipeline: pipeline})
	initial := acceptedRun(t, postRun(t, f, runPath(f.codes[0]), "", auth.Create))
	worker := startRunWorker(t, f, mux, 50*time.Millisecond)
	awaitRun(t, f, initial, asynq.TaskStateCompleted)
	source.block.Store(true)
	interrupted := acceptedRun(t, postRun(t, f, runPath(f.codes[0]), "", auth.Create))
	select {
	case <-source.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not reach cached input phase")
	}
	if f.pool.Stat().AcquiredConns() != 0 {
		t.Fatal("SQL connection escaped configuration phase")
	}
	worker.Shutdown()
	awaitRun(t, f, interrupted, asynq.TaskStatePending)
	price, err := f.store.GetPrice(f.ctx, f.codes[0])
	if err != nil || price.RunID != initial.TaskID {
		t.Fatal("shutdown replaced successful price", err)
	}
	source.block.Store(false)
	worker = startRunWorker(t, f, mux, time.Second)
	awaitRun(t, f, interrupted, asynq.TaskStateCompleted)
	source.block.Store(true)
	payload, _ := json.Marshal(bubblequeue.SinglePayload{BubbleCode: f.codes[0]})
	info, err := f.queue.Enqueue(asynq.NewTask(bubblequeue.TypeSingle, payload), asynq.Queue(f.config.Queue),
		asynq.Timeout(time.Second), asynq.MaxRetry(0), asynq.Retention(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	archived := awaitRun(t, f, bubbleruns.Response{TaskID: info.ID, Queue: info.Queue}, asynq.TaskStateArchived)
	worker.Shutdown()
	if archived.LastErr == "" || len(archived.Result) != 0 {
		t.Fatal("timed-out task claimed completion")
	}
	price, err = f.store.GetPrice(f.ctx, f.codes[0])
	latest, latestErr := f.store.GetLatestRun(f.ctx, f.codes[0])
	if err != nil || latestErr != nil || price.RunID != interrupted.TaskID || latest.RunID != interrupted.TaskID {
		t.Fatal("timeout changed saved price or latest completed attempt", err, latestErr)
	}
}
