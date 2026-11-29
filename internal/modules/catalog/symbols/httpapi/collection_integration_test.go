//go:build integration

package httpapi_test

import (
	"fmt"
	"net/url"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5"

	symbolhttp "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/httpapi"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestHTTPSymbolCollectionQueryCountsStayConstant(t *testing.T) {
	router, pool, counter, _ := fixture(t)
	rows, err := pool.Query(t.Context(), `INSERT INTO assets (title, code)
		SELECT 'Asset ' || n, 'ASSET_' || n FROM generate_series(1, 100) AS n RETURNING id`)
	if err != nil {
		t.Fatal(err)
	}
	assetIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	rows, err = pool.Query(t.Context(), `INSERT INTO symbols (asset_id, title, code, currency, is_active, priority)
		SELECT a.id, 'Quote ' || n, a.code || '_' || n, 'rial', n = 1, n
		FROM assets a CROSS JOIN generate_series(1, 2) AS n
		WHERE a.id = ANY($1::bigint[]) RETURNING id`, assetIDs)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 10, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			byID, byCode, byAsset := url.Values{}, url.Values{}, url.Values{}
			for i := range size {
				byID.Add("ids", strconv.FormatInt(ids[i], 10))
				byCode.Add("codes", fmt.Sprintf("ASSET_%d_1", i+1))
				byAsset.Add("ids", strconv.FormatInt(assetIDs[i], 10))
			}
			for _, path := range []string{"/admin/symbols/batch?" + byID.Encode(), "/admin/symbols/codes?" + byCode.Encode()} {
				counter.Count.Store(0)
				items := data[[]symbolhttp.SymbolResponse](t, request(t, router, "GET", path, "", auth.Read), 200)
				if len(items) != size || counter.Count.Load() != 1 {
					t.Fatalf("set: count=%d queries=%d", len(items), counter.Count.Load())
				}
			}
			counter.Count.Store(0)
			items := data[[]symbolhttp.SymbolResponse](t, request(t, router, "GET", "/admin/assets/batch/symbols?"+byAsset.Encode(), "", auth.Read), 200)
			if len(items) != size*2 || counter.Count.Load() != 1 {
				t.Fatalf("asset set: count=%d queries=%d", len(items), counter.Count.Load())
			}
			counter.Count.Store(0)
			page := testutil.ReadPage[symbolhttp.SymbolResponse](t, request(t, router, "GET", fmt.Sprintf("/admin/symbols?per_page=%d", size), "", auth.Read), 200)
			if page.Meta.HasPrev || page.Meta.TotalPages != (page.Meta.TotalItems+int64(size)-1)/int64(size) || page.Meta.TotalItems != 200 || len(page.Data) != size || counter.Count.Load() != 2 {
				t.Fatalf("page: %+v queries=%d", page, counter.Count.Load())
			}
			if pool.Stat().AcquiredConns() != 0 {
				t.Fatal("HTTP collection retained a pooled connection")
			}
		})
	}
	counter.Count.Store(0)
	second := testutil.ReadPage[symbolhttp.SymbolResponse](t, request(t, router, "GET", "/admin/symbols?page=2&per_page=3", "", auth.Read), 200)
	if !second.Meta.HasPrev || second.Meta.TotalPages != (second.Meta.TotalItems+2)/3 || second.Meta.TotalItems != 200 || len(second.Data) != 3 || counter.Count.Load() != 2 {
		t.Fatalf("second page lost its bounds or total: %+v queries=%d", second, counter.Count.Load())
	}
	for i, item := range second.Data {
		if item.Code != fmt.Sprintf("ASSET_%d_1", i+4) {
			t.Fatalf("service did not convert page 2 to the correct offset: %+v", second.Data)
		}
	}
	page := testutil.ReadPage[symbolhttp.SymbolResponse](t, request(t, router, "GET",
		fmt.Sprintf("/admin/symbols?asset_id=%d&q=ASSET_&is_active=false&page=51", assetIDs[0]), "", auth.Read), 200)
	if page.Meta.TotalItems != 1 || page.Data == nil || len(page.Data) != 0 || page.Meta.TotalPages != (page.Meta.TotalItems+1)/2 || !page.Meta.HasPrev || page.Meta.HasNext {
		t.Fatalf("empty page lost membership filters, total or configured default: %+v", page)
	}
	items := data[[]symbolhttp.SymbolResponse](t, request(t, router, "GET",
		"/admin/symbols/codes?codes=ASSET_1_2&codes=ASSET_1_2&codes=missing", "", auth.Read), 200)
	if len(items) != 1 || items[0].IsActive {
		t.Fatalf("code set lost inactive quote or repeated duplicates: %+v", items)
	}
	items = data[[]symbolhttp.SymbolResponse](t, request(t, router, "GET", "/admin/symbols/codes?codes=missing", "", auth.Read), 200)
	if items == nil || len(items) != 0 {
		t.Fatalf("empty match must be a JSON array: %+v", items)
	}
}
