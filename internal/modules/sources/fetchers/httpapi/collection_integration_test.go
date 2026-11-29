//go:build integration

package httpapi_test

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5"

	fetcherhttp "github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/httpapi"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestHTTPFetcherCollectionNativeQueries(t *testing.T) {
	router, pool, counter, parentID := fixture(t)
	rows, err := pool.Query(t.Context(), `INSERT INTO providers (group_id, title, code)
 SELECT group_id, 'Provider ' || n, 'P_' || n FROM providers CROSS JOIN generate_series(1,100) AS n
 WHERE id=$1 RETURNING id`, parentID)
	if err != nil {
		t.Fatal(err)
	}
	providerIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	rows, err = pool.Query(t.Context(), `INSERT INTO fetchers (provider_id, title, code, is_active, request, poll_interval_ns)
 SELECT p.id, 'Fetcher ' || n, p.code || '_' || n, n=1,
 '{"Method":"GET","URL":"https://example.invalid/quotes","Timeout":750000001}', 5000000001
 FROM providers p CROSS JOIN generate_series(1,2) AS n
 WHERE p.id=ANY($1::bigint[]) RETURNING id, code`, providerIDs)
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
			byID, byCode, byProvider := url.Values{}, url.Values{}, url.Values{}
			for i := range size {
				byID.Add("ids", strconv.FormatInt(identities[i].ID, 10))
				byCode.Add("codes", identities[i].Code)
				byProvider.Add("ids", strconv.FormatInt(providerIDs[i], 10))
			}
			for _, path := range []string{"/admin/fetchers/batch?" + byID.Encode(), "/admin/fetchers/codes?" + byCode.Encode()} {
				counter.Count.Store(0)
				items := data[[]fetcherhttp.FetcherResponse](t, request(t, router, "GET", path, "", auth.Read), 200)
				if len(items) != size || counter.Count.Load() != 1 {
					t.Fatalf("set size=%d queries=%d", len(items), counter.Count.Load())
				}
				want := make(map[int64]string, size)
				for _, identity := range identities[:size] {
					want[identity.ID] = identity.Code
				}
				for _, item := range items {
					if code, ok := want[item.ID]; !ok || code != item.Code || item.Request.Timeout != "750.000001ms" || item.PollInterval != "5.000000001s" {
						t.Fatalf("unexpected/duplicate fetcher: %+v", item)
					}
					delete(want, item.ID)
				}
			}
			counter.Count.Store(0)
			items := data[[]fetcherhttp.FetcherResponse](t, request(t, router, "GET", "/admin/providers/batch/fetchers?"+byProvider.Encode(), "", auth.Read), 200)
			if len(items) != size*2 || counter.Count.Load() != 1 {
				t.Fatalf("provider set size=%d queries=%d", len(items), counter.Count.Load())
			}
			membership := make(map[int64]int, size)
			for _, item := range items {
				membership[item.ProviderID]++
			}
			for _, id := range providerIDs[:size] {
				if membership[id] != 2 {
					t.Fatalf("lost provider %d membership: %+v", id, membership)
				}
			}
			counter.Count.Store(0)
			page := testutil.ReadPage[fetcherhttp.FetcherResponse](t, request(t, router, "GET", fmt.Sprintf("/admin/fetchers?per_page=%d", size), "", auth.Read), 200)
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
	second := testutil.ReadPage[fetcherhttp.FetcherResponse](t, request(t, router, "GET", "/admin/fetchers?page=2&per_page=3", "", auth.Read), 200)
	if !second.Meta.HasPrev || second.Meta.TotalPages != (second.Meta.TotalItems+2)/3 || second.Meta.TotalItems != 200 || len(second.Data) != 3 {
		t.Fatalf("second page: %+v", second)
	}
	for i, item := range second.Data {
		if item.ID != ids[3+i] {
			t.Fatalf("incorrect page offset: %+v", second.Data)
		}
	}
	path := fmt.Sprintf("/admin/fetchers?provider_id=%d&q=fetcher&is_active=false", providerIDs[0])
	page := testutil.ReadPage[fetcherhttp.FetcherResponse](t, request(t, router, "GET", path, "", auth.Read), 200)
	if page.Meta.TotalPages != (page.Meta.TotalItems+1)/2 || page.Meta.HasPrev || page.Meta.TotalItems != 1 || len(page.Data) != 1 || page.Data[0].IsActive || page.Data[0].ProviderID != providerIDs[0] {
		t.Fatalf("combined filters: %+v", page)
	}
	page = testutil.ReadPage[fetcherhttp.FetcherResponse](t, request(t, router, "GET", path+"&page=51", "", auth.Read), 200)
	if page.Meta.TotalItems != 1 || page.Data == nil || len(page.Data) != 0 {
		t.Fatalf("empty page lost total/array: %+v", page)
	}
	counter.Count.Store(0)
	children := data[[]fetcherhttp.FetcherResponse](t, request(t, router, "GET", fmt.Sprintf("/admin/providers/%d/fetchers", providerIDs[0]), "", auth.Read), 200)
	if len(children) != 2 || children[0].ID >= children[1].ID || children[0].ProviderID != providerIDs[0] || children[1].ProviderID != providerIDs[0] ||
		children[0].IsActive == children[1].IsActive || counter.Count.Load() != 1 {
		t.Fatalf("provider child read: %+v queries=%d", children, counter.Count.Load())
	}
	items := data[[]fetcherhttp.FetcherResponse](t, request(t, router, "GET", "/admin/fetchers/codes?codes=P_1_2&codes=P_1_2&codes=missing", "", auth.Read), 200)
	if len(items) != 1 || items[0].IsActive {
		t.Fatalf("duplicate/missing/inactive semantics: %+v", items)
	}
	for _, path := range []string{"/admin/fetchers/codes?codes=missing", "/admin/fetchers/batch?ids=999999", "/admin/providers/999999/fetchers", "/admin/providers/batch/fetchers?ids=999999"} {
		items := data[[]fetcherhttp.FetcherResponse](t, request(t, router, "GET", path, "", auth.Read), 200)
		if items == nil || len(items) != 0 {
			t.Fatalf("missing set must return []: %s %+v", path, items)
		}
	}
}
