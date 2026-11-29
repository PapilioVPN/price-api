//go:build integration

package httpapi_test

import (
	"fmt"
	"testing"

	extractorhttp "github.com/PapilioVPN/price-api/internal/modules/sources/extractors/httpapi"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPExtractorFetcherReadHasNoPaginationCutoff(t *testing.T) {
	router, pool, counter, fetcherID, symbolID := fixture(t)
	if _, err := pool.Exec(t.Context(), `INSERT INTO extractors (fetcher_id, symbol_id, title, code, is_active, format, fields)
		SELECT $1, $2, 'Mapping ' || n, 'MAPPING_' || n, n%2=0, 'json',
		'{"Price":{"Path":"$.gold.price","OnMissing":"error"}}'
		FROM generate_series(1,125) AS n`, fetcherID, symbolID); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	response := request(t, router, "GET", fmt.Sprintf("/admin/fetchers/%d/extractors", fetcherID), "", auth.Read)
	items := data[[]extractorhttp.ExtractorResponse](t, response, 200)
	if len(items) != 125 || counter.Count.Load() != 1 || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("fetcher mappings truncated: count=%d queries=%d", len(items), counter.Count.Load())
	}
	active := 0
	for i, item := range items {
		if item.FetcherID != fetcherID || item.SymbolID != symbolID || item.Fields.Price == nil || item.Fields.Price.Path != "$.gold.price" || i > 0 && item.ID <= items[i-1].ID {
			t.Fatalf("lost membership/path/order: %+v", item)
		}
		if item.IsActive {
			active++
		}
	}
	if active != 62 {
		t.Fatalf("aggregate read filtered inactive mappings: active=%d", active)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("fetcher read retained a connection")
	}
}
