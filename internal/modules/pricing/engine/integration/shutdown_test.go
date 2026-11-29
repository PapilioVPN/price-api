//go:build integration

package integration_test

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestEngineRunShutdownReturnsInterruptedTaskWithoutChangingQuotes(t *testing.T) {
	var block atomic.Bool
	entered, canceled := make(chan struct{}, 1), make(chan struct{}, 1)
	release := make(chan struct{})
	f := newRuntime(t, 1, func(w http.ResponseWriter, r *http.Request) {
		if block.Load() {
			select {
			case entered <- struct{}{}:
			default:
			}
			select {
			case <-r.Context().Done():
				canceled <- struct{}{}
			case <-release:
			}
			return
		}
		good(w, r)
	})
	t.Cleanup(func() { close(release) })
	path := fmt.Sprintf("/admin/fetchers/%d/runs", f.ids[0])
	before := accepted(t, request(t, f, path, "", auth.Create))
	worker := startWorker(t, f, 50*time.Millisecond)
	await(t, f, before, asynq.TaskStateCompleted)
	block.Store(true)
	run := accepted(t, request(t, f, path, "", auth.Create))
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not start source request")
	}
	worker.Shutdown()
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("shutdown did not cancel source HTTP")
	}
	await(t, f, run, asynq.TaskStatePending)
	quotes, err := f.store.GetQuotesBySymbolCode(f.ctx, f.symbol)
	if err != nil || len(quotes) != 1 || quotes[0].RunID != before.TaskID {
		t.Fatal("interrupted worker replaced saved quotes")
	}
	block.Store(false)
	recovery := startWorker(t, f, time.Second)
	await(t, f, run, asynq.TaskStateCompleted)
	recovery.Shutdown()
	quotes, err = f.store.GetQuotesBySymbolCode(f.ctx, f.symbol)
	if err != nil || quotes[0].RunID != run.TaskID {
		t.Fatal("recovered native task did not store its observation")
	}
}
