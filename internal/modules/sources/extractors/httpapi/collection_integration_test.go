//go:build integration

package httpapi_test

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5"

	extractorhttp "github.com/PapilioVPN/price-api/internal/modules/sources/extractors/httpapi"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestHTTPExtractorCollectionNativeQueries(t *testing.T) {
	router, pool, counter, fetcherID, symbolID := fixture(t)
	rows, err := pool.Query(t.Context(), `INSERT INTO fetchers (provider_id, title, code, request, poll_interval_ns)
 SELECT provider_id, 'Request ' || n, 'FETCHER_' || n, request, poll_interval_ns
 FROM fetchers CROSS JOIN generate_series(1,100) AS n WHERE id=$1 RETURNING id`, fetcherID)
	if err != nil {
		t.Fatal(err)
	}
	fetcherIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	rows, err = pool.Query(t.Context(), `INSERT INTO symbols (asset_id, title, code, currency)
 SELECT asset_id, 'Symbol ' || n, 'SYMBOL_' || n, currency FROM symbols
 CROSS JOIN generate_series(1,100) AS n WHERE id=$1 RETURNING id`, symbolID)
	if err != nil {
		t.Fatal(err)
	}
	symbolIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	rows, err = pool.Query(t.Context(), `INSERT INTO extractors (fetcher_id, symbol_id, title, code, is_active, format, fields)
 SELECT p.fetcher_id, p.symbol_id, 'Extractor ' || n, 'CODE_' || p.fetcher_id || '_' || n, n=1, $3, $4::jsonb
 FROM unnest($1::bigint[], $2::bigint[]) AS p(fetcher_id, symbol_id)
 CROSS JOIN generate_series(1,2) AS n RETURNING id, code`, fetcherIDs, symbolIDs, "json", map[string]any{"Price": map[string]string{"Path": "$.gold.price", "OnMissing": "error"}})
	if err != nil {
		t.Fatal(err)
	}
	type identity struct {
		ID   int64
		Code string
	}
	identities, err := pgx.CollectRows(rows, pgx.RowToStructByPos[identity])
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 10, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			byID, byCode, byFetcher, bySymbol := url.Values{}, url.Values{}, url.Values{}, url.Values{}
			for i := range size {
				byID.Add("ids", strconv.FormatInt(identities[i].ID, 10))
				byCode.Add("codes", identities[i].Code)
				byFetcher.Add("ids", strconv.FormatInt(fetcherIDs[i], 10))
				bySymbol.Add("ids", strconv.FormatInt(symbolIDs[i], 10))
			}
			for _, path := range []string{"/admin/extractors/batch?" + byID.Encode(), "/admin/extractors/codes?" + byCode.Encode()} {
				counter.Count.Store(0)
				items := data[[]extractorhttp.ExtractorResponse](t, request(t, router, "GET", path, "", auth.Read), 200)
				if len(items) != size || counter.Count.Load() != 1 {
					t.Fatalf("set size=%d queries=%d", len(items), counter.Count.Load())
				}
				want := make(map[int64]string, size)
				for _, identity := range identities[:size] {
					want[identity.ID] = identity.Code
				}
				for _, item := range items {
					if code, ok := want[item.ID]; !ok || code != item.Code || item.Fields.Price == nil || item.Fields.Price.Path != "$.gold.price" {
						t.Fatalf("unexpected/duplicate extractor: %+v", item)
					}
					delete(want, item.ID)
				}
			}
			counter.Count.Store(0)
			items := data[[]extractorhttp.ExtractorResponse](t, request(t, router, "GET", "/admin/fetchers/batch/extractors?"+byFetcher.Encode(), "", auth.Read), 200)
			if len(items) != size*2 || counter.Count.Load() != 1 {
				t.Fatalf("fetcher set size=%d queries=%d", len(items), counter.Count.Load())
			}
			membership := make(map[int64]int, size)
			for _, item := range items {
				membership[item.FetcherID]++
			}
			for _, id := range fetcherIDs[:size] {
				if membership[id] != 2 {
					t.Fatalf("lost fetcher %d membership: %+v", id, membership)
				}
			}
			counter.Count.Store(0)
			bySymbols := data[[]extractorhttp.ExtractorResponse](t, request(t, router, "GET", "/admin/symbols/batch/extractors?"+bySymbol.Encode(), "", auth.Read), 200)
			if len(bySymbols) != size*2 || counter.Count.Load() != 1 {
				t.Fatalf("symbol set count=%d queries=%d", len(bySymbols), counter.Count.Load())
			}
			membership = make(map[int64]int)
			for _, item := range bySymbols {
				membership[item.SymbolID]++
			}
			for _, id := range symbolIDs[:size] {
				if membership[id] != 2 {
					t.Fatalf("symbol %d lost mapping", id)
				}
			}
			counter.Count.Store(0)
			page := testutil.ReadPage[extractorhttp.ExtractorResponse](t, request(t, router, "GET", fmt.Sprintf("/admin/extractors?per_page=%d", size), "", auth.Read), 200)
			if page.Meta.HasPrev || page.Meta.TotalPages != (page.Meta.TotalItems+int64(size)-1)/int64(size) || page.Meta.TotalItems != 200 || len(page.Data) != size || counter.Count.Load() != 2 {
				t.Fatalf("page: %+v queries=%d", page, counter.Count.Load())
			}
			if pool.Stat().AcquiredConns() != 0 {
				t.Fatal("collection retained a connection")
			}
		})
	}
	ids := make([]int64, len(identities))
	for i, item := range identities {
		ids[i] = item.ID
	}
	slices.Sort(ids)
	second := testutil.ReadPage[extractorhttp.ExtractorResponse](t, request(t, router, "GET", "/admin/extractors?page=2&per_page=3", "", auth.Read), 200)
	if !second.Meta.HasPrev || second.Meta.TotalPages != (second.Meta.TotalItems+2)/3 || second.Meta.TotalItems != 200 || len(second.Data) != 3 {
		t.Fatalf("second page: %+v", second)
	}
	for i, item := range second.Data {
		if item.ID != ids[3+i] {
			t.Fatalf("incorrect page offset: %+v", second.Data)
		}
	}
	path := fmt.Sprintf("/admin/extractors?fetcher_id=%d&symbol_id=%d&q=extractor&is_active=false", fetcherIDs[0], symbolIDs[0])
	page := testutil.ReadPage[extractorhttp.ExtractorResponse](t, request(t, router, "GET", path, "", auth.Read), 200)
	if page.Meta.TotalPages != (page.Meta.TotalItems+1)/2 || page.Meta.HasPrev || page.Meta.TotalItems != 1 || len(page.Data) != 1 || page.Data[0].IsActive || page.Data[0].FetcherID != fetcherIDs[0] {
		t.Fatalf("combined filters: %+v", page)
	}
	page = testutil.ReadPage[extractorhttp.ExtractorResponse](t, request(t, router, "GET", path+"&page=51", "", auth.Read), 200)
	if page.Meta.TotalItems != 1 || page.Data == nil || len(page.Data) != 0 {
		t.Fatalf("empty page lost total/array: %+v", page)
	}
	counter.Count.Store(0)
	children := data[[]extractorhttp.ExtractorResponse](t, request(t, router, "GET", fmt.Sprintf("/admin/fetchers/%d/extractors", fetcherIDs[0]), "", auth.Read), 200)
	if len(children) != 2 || children[0].ID >= children[1].ID || children[0].FetcherID != fetcherIDs[0] || children[1].FetcherID != fetcherIDs[0] ||
		children[0].IsActive == children[1].IsActive || counter.Count.Load() != 1 {
		t.Fatalf("fetcher child read: %+v queries=%d", children, counter.Count.Load())
	}
	counter.Count.Store(0)
	bySymbolItems := data[[]extractorhttp.ExtractorResponse](t, request(t, router, "GET", fmt.Sprintf("/admin/symbols/%d/extractors", symbolIDs[0]), "", auth.Read), 200)
	if len(bySymbolItems) != 2 || bySymbolItems[0].SymbolID != symbolIDs[0] || bySymbolItems[1].SymbolID != symbolIDs[0] || counter.Count.Load() != 1 {
		t.Fatalf("symbol children count=%d queries=%d", len(bySymbolItems), counter.Count.Load())
	}
	items := data[[]extractorhttp.ExtractorResponse](t, request(t, router, "GET", "/admin/extractors/codes?codes=CODE_2_2&codes=CODE_2_2&codes=missing", "", auth.Read), 200)
	if len(items) != 1 || items[0].IsActive {
		t.Fatalf("duplicate/missing/inactive semantics: %+v", items)
	}
	for _, path := range []string{"/admin/extractors/codes?codes=missing", "/admin/extractors/batch?ids=999999", "/admin/fetchers/999999/extractors", "/admin/fetchers/batch/extractors?ids=999999", "/admin/symbols/999999/extractors", "/admin/symbols/batch/extractors?ids=999999"} {
		items := data[[]extractorhttp.ExtractorResponse](t, request(t, router, "GET", path, "", auth.Read), 200)
		if items == nil || len(items) != 0 {
			t.Fatalf("missing set must return []: %s %+v", path, items)
		}
	}
}
