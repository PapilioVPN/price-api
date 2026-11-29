//go:build integration

package pipelines_test

import (
	"errors"
	"testing"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

func TestEnginePipelineSinglePersistsAndObservesConfigurationChanges(t *testing.T) {
	f := setup(t, 1, good)
	result, err := f.single.Run(f.ctx, "single", f.ids[0])
	if err != nil || result.Err != nil || result.FetcherID != f.ids[0] || result.ProviderID != f.providerID ||
		*result.Observation.Extractors[0].Quote.Fields.Price.Value != 101 {
		t.Fatalf("single pipeline: error=%v source=%v", err, result.Err)
	}
	assertPhases(t, f, 2)
	if f.calls.Load() != 1 || f.store.transport.closed.Load() != 1 || f.store.single.Load() != 1 || f.store.collection.Load() != 0 {
		t.Fatal("single path used a collection or retained HTTP response")
	}
	quotes, err := f.store.GetQuotesBySymbolCode(f.ctx, f.symbol)
	if err != nil || len(quotes) != 1 || *quotes[0].Fields.Price.Value != 101 || *quotes[0].Fields.SellPrice.Value != 0 || *quotes[0].Fields.Fee.Value != 2 {
		t.Fatal("completed single pipeline did not preserve cached fields")
	}
	// Prepared requests bind current credentials, and revised paths compile again.
	if _, err := f.pool.Exec(f.ctx, `UPDATE providers SET credentials='{"token":"changed"}'::jsonb WHERE id=$1`, f.providerID); err != nil {
		t.Fatal(err)
	}
	f.token.Store("changed")
	if _, err := f.pool.Exec(f.ctx, `UPDATE extractors SET fields=jsonb_set(fields,'{Price,Path}','"$.updated"'),updated_at=clock_timestamp() WHERE fetcher_id=$1`, f.ids[0]); err != nil {
		t.Fatal(err)
	}
	f.reset()
	result, err = f.single.Run(f.ctx, "updated", f.ids[0])
	if err != nil || result.Err != nil || *result.Observation.Extractors[0].Quote.Fields.Price.Value != 202 {
		t.Fatalf("revised pipeline: %v", err)
	}
	assertPhases(t, f, 2)
	if _, err := f.pool.Exec(f.ctx, `UPDATE fetchers SET is_active=false WHERE id=$1`, f.ids[0]); err != nil {
		t.Fatal(err)
	}
	f.reset()
	if _, err := f.single.Run(f.ctx, "inactive", f.ids[0]); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("inactive fetcher: %v", err)
	}
	if f.queries.Count.Load() != 1 || f.calls.Load() != 2 || f.redis.Pipelines.Load() != 0 || f.store.single.Load() != 2 {
		t.Fatal("inactive fetcher performed external work or storage")
	}
	quotes, err = f.store.GetQuotesBySymbolCode(f.ctx, f.symbol)
	if err != nil || quotes[0].RunID != "updated" {
		t.Fatal("ineligible execution replaced latest saved observation")
	}
}
