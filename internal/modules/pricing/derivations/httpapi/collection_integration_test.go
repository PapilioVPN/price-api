//go:build integration

package httpapi_test

import (
	"fmt"
	"net/url"
	"reflect"
	"testing"

	api "github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/httpapi"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestDerivationHTTPNativeCollectionsAndCompleteSnapshots(t *testing.T) {
	router, pool, counter := fixture(t, 123)
	for _, size := range []int{1, 10, 100} {
		saved := data[[]api.Response](t, request(t, router, "PUT", batchPath, batchBody(size), auth.Update))
		if len(saved) != size {
			t.Fatal("batch save", len(saved))
		}
		queries(t, pool, counter, 2)
		byCode := make(map[string]api.Response, len(saved))
		for _, value := range saved {
			byCode[value.AssetCode] = value
		}
		query := url.Values{}
		for i := range size {
			query.Add("codes", fmt.Sprintf("A%03d", i+1))
		}
		got := data[[]api.Response](t, request(t, router, "GET", batchPath+"?"+query.Encode(), "", auth.Read))
		if len(got) != size {
			t.Fatal("batch read", len(got))
		}
		for _, value := range got {
			if !reflect.DeepEqual(value, byCode[value.AssetCode]) {
				t.Fatal("batch read changed configuration", value)
			}
		}
		queries(t, pool, counter, 1)
		got = data[[]api.Response](t, request(t, router, "GET", sourceBatchPath+"?codes=BASE&codes=BASE&codes=base", "", auth.Read))
		if len(got) != size {
			t.Fatal("source set omitted destinations or duplicated rows", len(got))
		}
		queries(t, pool, counter, 1)
		deleted := data[[]api.Response](t, request(t, router, "DELETE", batchPath+"?"+query.Encode(), "", auth.Delete))
		if len(deleted) != size {
			t.Fatal("batch delete", len(deleted))
		}
		for _, value := range deleted {
			if !reflect.DeepEqual(value, byCode[value.AssetCode]) {
				t.Fatal("batch delete changed returned configuration", value)
			}
		}
		queries(t, pool, counter, 1)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO asset_derivations
		(asset_code,source_asset_code,multiplier,divisor,rounding_increment)
		SELECT code,'BASE','4.331802','1',1000 FROM assets WHERE code LIKE 'A%'`); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	all := data[[]api.Response](t, request(t, router, "GET", allPath, "", auth.Read))
	if len(all) != 123 || all[0].AssetCode != "A001" || all[122].AssetCode != "A123" {
		t.Fatal("complete ordered snapshot truncated", len(all))
	}
	queries(t, pool, counter, 1)
	if got := data[[]api.Response](t, request(t, router, "GET", sourcePath("BASE"), "", auth.Read)); !reflect.DeepEqual(got, all) {
		t.Fatal("source aggregate truncated", len(got))
	}
	queries(t, pool, counter, 1)
	if got := data[[]api.Response](t, request(t, router, "GET", sourceBatchPath+"?codes=BASE", "", auth.Read)); len(got) != 123 {
		t.Fatal("source set incorrectly bounded by returned rows", len(got))
	}
	queries(t, pool, counter, 1)
	for _, endpoint := range []string{batchPath + "?codes=missing&codes=missing", sourcePath("base"), sourceBatchPath + "?codes=base"} {
		if got := data[[]api.Response](t, request(t, router, "GET", endpoint, "", auth.Read)); got == nil || len(got) != 0 {
			t.Fatal("missing exact codes", got)
		}
		queries(t, pool, counter, 1)
	}
	var count int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM assets").Scan(&count); err != nil || count != 125 {
		t.Fatal("batch configuration changes touched catalog", count, err)
	}
}
