//go:build integration

package pipelines_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"testing"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

func TestEnginePipelineCollectionUsesConstantStorageDispatches(t *testing.T) {
	for _, size := range []int{1, 10, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			f := setup(t, size, good)
			results, err := f.collection.RunActive(f.ctx, "active", 3)
			if err != nil || len(results) != size {
				t.Fatalf("collection: count=%d error=%v", len(results), err)
			}
			assertPhases(t, f, 2)
			if f.calls.Load() != int64(size) || f.store.transport.closed.Load() != int64(size) || f.store.single.Load() != 0 || f.store.collection.Load() != 1 || f.maximum.Load() > 3 {
				t.Fatal("batch path repeated single storage or exceeded concurrency")
			}
			for i, result := range results {
				if result.Err != nil || result.FetcherID != f.ids[i] || *result.Observation.Extractors[0].Quote.Fields.Price.Value != 101 {
					t.Fatal("result order, identity or extraction was lost")
				}
			}
			quotes, err := f.store.GetQuotesBySymbolCode(f.ctx, f.symbol)
			if err != nil || len(quotes) != size {
				t.Fatal("complete collection was not stored")
			}
		})
	}
}

func TestEnginePipelineExplicitSetProviderAndEmptyScopes(t *testing.T) {
	f := setup(t, 3, good)
	if _, err := f.pool.Exec(f.ctx, `WITH p AS (
 INSERT INTO providers(group_id,title,code,credentials)
 SELECT group_id,'Other',$2 || 'Q',credentials FROM providers WHERE id=$1 RETURNING id)
 UPDATE fetchers SET provider_id=p.id FROM p WHERE fetchers.id=$3`, f.providerID, f.prefix, f.ids[2]); err != nil {
		t.Fatal(err)
	}
	f.reset()
	results, err := f.collection.RunByFetcherIDs(f.ctx, "set", []int64{f.ids[2], f.ids[0], f.ids[0], 999999}, 2)
	if err != nil || len(results) != 2 || results[0].FetcherID != f.ids[0] || results[1].FetcherID != f.ids[2] {
		t.Fatalf("native set: count=%d error=%v", len(results), err)
	}
	assertPhases(t, f, 2)
	f.reset()
	results, err = f.collection.RunByProviderID(f.ctx, "provider", f.providerID, 2)
	if err != nil || len(results) != 2 {
		t.Fatalf("provider aggregate: count=%d error=%v", len(results), err)
	}
	for _, result := range results {
		if result.ProviderID != f.providerID {
			t.Fatal("provider scope fetched another provider")
		}
	}
	assertPhases(t, f, 2)
	f.reset()
	if results, err := f.collection.RunByFetcherIDs(f.ctx, "empty", nil, 2); err != nil || results == nil || len(results) != 0 {
		t.Fatal("empty set failed")
	}
	if f.queries.Count.Load() != 0 || f.redis.Pipelines.Load() != 0 || f.calls.Load() != 4 {
		t.Fatal("empty set performed I/O")
	}
	if results, err := f.collection.RunByProviderID(f.ctx, "missing", 999999, 2); err != nil || len(results) != 0 {
		t.Fatal("empty provider scope failed")
	}
	if f.queries.Count.Load() != 1 || f.redis.Pipelines.Load() != 0 || f.calls.Load() != 4 {
		t.Fatal("empty provider scope performed work beyond its read")
	}
	if _, err := f.pool.Exec(f.ctx, `UPDATE fetchers SET is_active=false`); err != nil {
		t.Fatal(err)
	}
	f.reset()
	if results, err := f.collection.RunActive(f.ctx, "none", 2); err != nil || len(results) != 0 {
		t.Fatal("empty active set failed")
	}
	if f.queries.Count.Load() != 1 || f.redis.Pipelines.Load() != 0 || f.calls.Load() != 4 {
		t.Fatal("empty active set wrote or fetched")
	}
}

func TestEnginePipelineStoresIndependentSourceAndFieldFailures(t *testing.T) {
	f := setup(t, 4, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("index") {
		case "0":
			w.WriteHeader(401)
			io.WriteString(w, `{"error":"auth"}`)
		case "1":
			io.WriteString(w, `{"price":?}`)
		case "2":
			io.WriteString(w, `{"price":3,"buy":"invalid"}`)
		default:
			good(w, r)
		}
	})
	results, err := f.collection.RunActive(f.ctx, "mixed", 2)
	if err != nil || len(results) != 4 {
		t.Fatalf("source failures aborted pipeline: %v", err)
	}
	assertPhases(t, f, 2)
	want := []domain.ExtractorStatus{domain.ExtractorFetchFailed, domain.ExtractorError, domain.ExtractorPartial, domain.ExtractorSuccess}
	for i, result := range results {
		if result.Observation.Extractors[0].Quote.Status != want[i] || ((i < 3) != (result.Err != nil)) {
			t.Fatal("one source failure changed another outcome")
		}
	}
	if !errors.Is(results[0].Err, domain.ErrHTTPStatus) {
		t.Fatal("HTTP failure cause was lost")
	}
	var syntax *json.SyntaxError
	if !errors.As(results[1].Err, &syntax) {
		t.Fatal("native document failure cause was lost")
	}
	for i := range 4 {
		state, err := f.store.GetExtractorState(f.ctx, f.extractor(i))
		if err != nil || state == nil || state.Latest.Status != want[i] {
			t.Fatal("source outcome was not stored")
		}
		if i == 0 && (state.Statistics.Runs != 0 || state.Statistics.Errors != 0) {
			t.Fatal("HTTP failure counted as extractor execution")
		}
		if (i == 1 || i == 2) && (state.Statistics.Runs != 1 || state.Statistics.Errors != 1) {
			t.Fatal("extractor error statistics lost")
		}
	}
}

func TestEnginePipelineHonorsConcurrentHTTPBound(t *testing.T) {
	entered, release := make(chan struct{}, 4), make(chan struct{})
	f := setup(t, 4, func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		select {
		case <-release:
			good(w, r)
		case <-r.Context().Done():
		}
	})
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	done := make(chan error, 1)
	go func() { _, err := f.collection.RunActive(f.ctx, "bounded", 2); done <- err }()
	for range 2 {
		select {
		case <-entered:
		case <-f.ctx.Done():
			t.Fatal("HTTP requests did not overlap")
		}
	}
	if f.maximum.Load() != 2 {
		t.Fatalf("concurrency=%d", f.maximum.Load())
	}
	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-f.ctx.Done():
		t.Fatal("pipeline did not finish")
	}
	assertPhases(t, f, 2)
}
