//go:build integration

package definitions_test

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5"

	providerdefinitions "github.com/PapilioVPN/price-api/internal/modules/sources/providers/httpapi/definitions"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestHTTPProviderCollectionNativeQueries(t *testing.T) {
	router, pool, counter, _ := fixture(t)
	rows, err := pool.Query(t.Context(), `INSERT INTO source_groups (title, code)
		SELECT 'Group ' || n, 'GROUP_' || n FROM generate_series(1,100) AS n RETURNING id`)
	if err != nil {
		t.Fatal(err)
	}
	groupIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	rows, err = pool.Query(t.Context(), `INSERT INTO providers (group_id, title, code, is_active)
		SELECT g.id, 'Provider ' || n, g.code || '_' || n, n=1
		FROM source_groups g CROSS JOIN generate_series(1,2) AS n
		WHERE g.id=ANY($1::bigint[]) RETURNING id, code`, groupIDs)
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
			byID, byCode, byGroup := url.Values{}, url.Values{}, url.Values{}
			for i := range size {
				byID.Add("ids", strconv.FormatInt(identities[i].ID, 10))
				byCode.Add("codes", identities[i].Code)
				byGroup.Add("ids", strconv.FormatInt(groupIDs[i], 10))
			}
			for _, path := range []string{"/admin/providers/batch?" + byID.Encode(), "/admin/providers/codes?" + byCode.Encode()} {
				counter.Count.Store(0)
				items := data[[]providerdefinitions.ProviderResponse](t, request(t, router, "GET", path, "", auth.Read), 200)
				if len(items) != size || counter.Count.Load() != 1 {
					t.Fatalf("set size=%d queries=%d", len(items), counter.Count.Load())
				}
				want := make(map[int64]string, size)
				for _, identity := range identities[:size] {
					want[identity.ID] = identity.Code
				}
				for _, item := range items {
					if code, ok := want[item.ID]; !ok || code != item.Code {
						t.Fatalf("unexpected/duplicate provider: %+v", item)
					}
					delete(want, item.ID)
				}
			}
			counter.Count.Store(0)
			items := data[[]providerdefinitions.ProviderResponse](t, request(t, router, "GET", "/admin/source-groups/batch/providers?"+byGroup.Encode(), "", auth.Read), 200)
			if len(items) != size*2 || counter.Count.Load() != 1 {
				t.Fatalf("group set size=%d queries=%d", len(items), counter.Count.Load())
			}
			membership := make(map[int64]int, size)
			for _, item := range items {
				membership[item.GroupID]++
			}
			for _, id := range groupIDs[:size] {
				if membership[id] != 2 {
					t.Fatalf("lost group %d membership: %+v", id, membership)
				}
			}
			counter.Count.Store(0)
			page := testutil.ReadPage[providerdefinitions.ProviderResponse](t, request(t, router, "GET", fmt.Sprintf("/admin/providers?per_page=%d", size), "", auth.Read), 200)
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
	second := testutil.ReadPage[providerdefinitions.ProviderResponse](t, request(t, router, "GET", "/admin/providers?page=2&per_page=3", "", auth.Read), 200)
	if !second.Meta.HasPrev || second.Meta.TotalPages != (second.Meta.TotalItems+2)/3 || second.Meta.TotalItems != 200 || len(second.Data) != 3 {
		t.Fatalf("second page: %+v", second)
	}
	for i, item := range second.Data {
		if item.ID != ids[3+i] {
			t.Fatalf("incorrect page offset: %+v", second.Data)
		}
	}
	path := fmt.Sprintf("/admin/providers?group_id=%d&q=provider&is_active=false", groupIDs[0])
	page := testutil.ReadPage[providerdefinitions.ProviderResponse](t, request(t, router, "GET", path, "", auth.Read), 200)
	if page.Meta.TotalPages != (page.Meta.TotalItems+1)/2 || page.Meta.HasPrev || page.Meta.TotalItems != 1 || len(page.Data) != 1 || page.Data[0].IsActive || page.Data[0].GroupID != groupIDs[0] {
		t.Fatalf("combined filters: %+v", page)
	}
	page = testutil.ReadPage[providerdefinitions.ProviderResponse](t, request(t, router, "GET", path+"&page=51", "", auth.Read), 200)
	if page.Meta.TotalItems != 1 || page.Data == nil || len(page.Data) != 0 {
		t.Fatalf("empty page lost total/array: %+v", page)
	}
	counter.Count.Store(0)
	children := data[[]providerdefinitions.ProviderResponse](t, request(t, router, "GET", fmt.Sprintf("/admin/source-groups/%d/providers", groupIDs[0]), "", auth.Read), 200)
	if len(children) != 2 || children[0].ID >= children[1].ID || children[0].GroupID != groupIDs[0] || children[1].GroupID != groupIDs[0] ||
		children[0].IsActive == children[1].IsActive || counter.Count.Load() != 1 {
		t.Fatalf("group child read: %+v queries=%d", children, counter.Count.Load())
	}
	items := data[[]providerdefinitions.ProviderResponse](t, request(t, router, "GET", "/admin/providers/codes?codes=GROUP_1_2&codes=GROUP_1_2&codes=missing", "", auth.Read), 200)
	if len(items) != 1 || items[0].IsActive {
		t.Fatalf("duplicate/missing/inactive semantics: %+v", items)
	}
	for _, path := range []string{"/admin/providers/codes?codes=missing", "/admin/providers/batch?ids=999999", "/admin/source-groups/999999/providers", "/admin/source-groups/batch/providers?ids=999999"} {
		items := data[[]providerdefinitions.ProviderResponse](t, request(t, router, "GET", path, "", auth.Read), 200)
		if items == nil || len(items) != 0 {
			t.Fatalf("missing set must return []: %s %+v", path, items)
		}
	}
}
