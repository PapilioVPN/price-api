//go:build integration

package pipelines_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

func TestEnginePipelineSingleSourceFailureIsAStoredOutcome(t *testing.T) {
	f := setup(t, 1, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(401)
		io.WriteString(w, `{"error":"auth"}`)
	})
	result, err := f.single.Run(f.ctx, "auth", f.ids[0])
	if err != nil || !errors.Is(result.Err, domain.ErrHTTPStatus) || result.Observation.Run.Status != domain.FetcherError ||
		result.Observation.Extractors[0].Run.Status != domain.ExtractorFetchFailed || result.Response.StatusCode != 401 {
		t.Fatalf("stored source error became a pipeline failure: %v", err)
	}
	assertPhases(t, f, 2)
	state, err := f.store.GetFetcherState(f.ctx, f.code(0))
	if err != nil || state.Statistics.Errors != 1 || *state.Latest.HTTPStatusCode != 401 {
		t.Fatal("failed fetch was not recorded")
	}
}

func TestEnginePipelineSingleCancellationPreservesSavedQuotes(t *testing.T) {
	var block atomic.Bool
	entered := make(chan struct{}, 1)
	f := setup(t, 1, func(w http.ResponseWriter, r *http.Request) {
		if block.Load() {
			entered <- struct{}{}
			<-r.Context().Done()
			return
		}
		good(w, r)
	})
	if _, err := f.single.Run(f.ctx, "before", f.ids[0]); err != nil {
		t.Fatal(err)
	}
	f.reset()
	block.Store(true)
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := f.single.Run(ctx, "canceled", f.ids[0]); done <- err }()
	select {
	case <-entered:
	case <-f.ctx.Done():
		t.Fatal("HTTP did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation: %v", err)
		}
	case <-f.ctx.Done():
		t.Fatal("HTTP did not release")
	}
	if f.redis.Pipelines.Load() != 0 || f.store.single.Load() != 1 || f.store.transport.open.Load() != 0 || f.pool.Stat().AcquiredConns() != 0 {
		t.Fatal("interrupted single submitted a price update or retained resources")
	}
	quotes, err := f.store.GetQuotesBySymbolCode(f.ctx, f.symbol)
	if err != nil || quotes[0].RunID != "before" {
		t.Fatal("canceled execution replaced the saved quote")
	}
}

func TestEnginePipelineCollectionCancellationDoesNotPersistPartialResults(t *testing.T) {
	var block atomic.Bool
	entered := make(chan struct{}, 1)
	f := setup(t, 2, func(w http.ResponseWriter, r *http.Request) {
		if block.Load() && r.URL.Query().Get("index") == "1" {
			entered <- struct{}{}
			<-r.Context().Done()
			return
		}
		good(w, r)
	})
	if _, err := f.collection.RunActive(f.ctx, "before", 2); err != nil {
		t.Fatal(err)
	}
	f.reset()
	block.Store(true)
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		results, err := f.collection.RunActive(ctx, "interrupted", 2)
		if results != nil {
			t.Error("interrupted batch returned partial outcomes")
		}
		done <- err
	}()
	select {
	case <-entered:
	case <-f.ctx.Done():
		t.Fatal("HTTP did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation: %v", err)
		}
	case <-f.ctx.Done():
		t.Fatal("concurrent HTTP did not release")
	}
	if f.redis.Pipelines.Load() != 0 || f.store.collection.Load() != 1 || f.store.single.Load() != 0 || f.store.transport.open.Load() != 0 || f.pool.Stat().AcquiredConns() != 0 {
		t.Fatal("interrupted collection submitted partial storage or retained resources")
	}
	quotes, err := f.store.GetQuotesBySymbolCode(f.ctx, f.symbol)
	if err != nil || len(quotes) != 2 {
		t.Fatal("saved collection was lost")
	}
	for _, quote := range quotes {
		if quote.RunID != "before" {
			t.Fatal("partial run replaced a saved observation")
		}
	}
}

func TestEnginePipelineStorageFailuresAreReturnedAfterClosedHTTP(t *testing.T) {
	f := setup(t, 2, good)
	if err := f.store.Client.Set(f.ctx, "pricing:engine:quotes:"+f.symbol, "wrong-type", 0).Err(); err != nil {
		t.Fatal(err)
	}
	f.reset()
	result, err := f.single.Run(f.ctx, "single-failure", f.ids[0])
	if err == nil || !strings.Contains(err.Error(), "WRONGTYPE") || result.Err != nil || result.Observation.Run.RunID != "single-failure" {
		t.Fatalf("single storage error lost: %v", err)
	}
	assertPhases(t, f, 2)
	f.reset()
	results, err := f.collection.RunActive(f.ctx, "batch-failure", 2)
	if err == nil || !strings.Contains(err.Error(), "WRONGTYPE") || len(results) != 2 || results[0].Err != nil {
		t.Fatalf("collection storage error lost: %v", err)
	}
	assertPhases(t, f, 2)
	if f.calls.Load() != 3 || f.store.single.Load() != 1 || f.store.collection.Load() != 1 {
		t.Fatal("failed storage retried external requests or used the wrong storage path")
	}
}

func TestEnginePipelineRejectsInvalidInputsAndReadFailuresBeforeHTTP(t *testing.T) {
	f := setup(t, 1, good)
	if _, err := f.single.Run(f.ctx, "invalid", 0); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatal("invalid single ID accepted")
	}
	if _, err := f.collection.RunActive(f.ctx, "invalid", 0); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatal("invalid concurrency accepted")
	}
	if _, err := f.collection.RunByFetcherIDs(f.ctx, "invalid", []int64{-1}, 1); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatal("invalid ID set accepted")
	}
	if _, err := f.collection.RunByProviderID(f.ctx, "invalid", 0, 1); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatal("invalid provider accepted")
	}
	if _, err := f.single.Run(f.ctx, " ", f.ids[0]); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatal("blank run ID accepted")
	}
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	if _, err := f.collection.RunActive(ctx, "canceled", 1); !errors.Is(err, context.Canceled) {
		t.Fatal("parent cancellation lost")
	}
	if f.queries.Count.Load() != 0 || f.calls.Load() != 0 || f.redis.Pipelines.Load() != 0 {
		t.Fatal("invalid input performed I/O")
	}
	if _, err := f.pool.Exec(f.ctx, `ALTER TABLE extractors RENAME TO hidden_extractors`); err != nil {
		t.Fatal(err)
	}
	f.reset()
	_, err := f.collection.RunActive(f.ctx, "read-failure", 1)
	var native *pgconn.PgError
	if !errors.As(err, &native) || native.Code != "42P01" || f.queries.Count.Load() != 2 || f.calls.Load() != 0 || f.redis.Pipelines.Load() != 0 || f.pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("native read failure was lost or allowed side effects: %v", err)
	}
}
