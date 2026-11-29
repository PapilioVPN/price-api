//go:build integration

package httpapi_test

import (
	"fmt"
	"net/url"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5"

	settingshttp "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/httpapi"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPPricingSettingsCompleteCollectionsAndNativeSets(t *testing.T) {
	router, pool, counter, _ := fixture(t)
	if _, err := pool.Exec(t.Context(), `INSERT INTO assets (title, code)
		SELECT 'Asset ' || n, 'ASSET_' || n FROM generate_series(1,124) n`); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(t.Context(), `INSERT INTO asset_pricing_settings (asset_id, is_active, interval_ns, aggregation, group_priorities)
		SELECT id, id%2=1, 5000000000, 'median', '[{"GroupCode":"WORLD","Priority":0}]'::jsonb FROM assets RETURNING asset_id`)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 10, 100} {
		values := url.Values{}
		for _, id := range ids[:size] {
			values.Add("ids", strconv.FormatInt(id, 10))
		}
		counter.Count.Store(0)
		items := data[[]settingshttp.AssetSettingsResponse](t, request(t, router, "GET", "/admin/assets/batch/pricing-settings?"+values.Encode(), "", auth.Read), 200)
		if len(items) != size || counter.Count.Load() != 1 {
			t.Fatalf("set size=%d queries=%d", len(items), counter.Count.Load())
		}
		want := make(map[int64]bool, size)
		for _, id := range ids[:size] {
			want[id] = true
		}
		for _, item := range items {
			if !want[item.AssetID] || len(item.GroupPriorities) != 1 || item.GroupPriorities[0].GroupCode != "WORLD" || item.Interval != "5s" {
				t.Fatalf("lost unique membership/configuration: %+v", item)
			}
			delete(want, item.AssetID)
		}
	}
	for _, test := range []struct {
		path  string
		count int
	}{
		{"/admin/pricing/asset-settings", 125}, {"/admin/pricing/asset-settings/active", 63},
	} {
		counter.Count.Store(0)
		items := data[[]settingshttp.AssetSettingsResponse](t, request(t, router, "GET", test.path, "", auth.Read), 200)
		if len(items) != test.count || counter.Count.Load() != 1 {
			t.Fatalf("complete snapshot %s: count=%d queries=%d", test.path, len(items), counter.Count.Load())
		}
		for i, item := range items {
			if i > 0 && item.AssetID <= items[i-1].AssetID || test.count == 63 && !item.IsActive {
				t.Fatal("collection lost ordering or activity")
			}
		}
	}
	items := data[[]settingshttp.AssetSettingsResponse](t, request(t, router, "GET",
		fmt.Sprintf("/admin/assets/batch/pricing-settings?ids=%d&ids=%d&ids=999999", ids[0], ids[0]), "", auth.Read), 200)
	if len(items) != 1 || items[0].AssetID != ids[0] {
		t.Fatal("set must omit duplicates and missing members")
	}
	if _, err := pool.Exec(t.Context(), "DELETE FROM asset_pricing_settings"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/admin/pricing/asset-settings", "/admin/pricing/asset-settings/active", "/admin/assets/batch/pricing-settings?ids=999999"} {
		items := data[[]settingshttp.AssetSettingsResponse](t, request(t, router, "GET", path, "", auth.Read), 200)
		if items == nil || len(items) != 0 {
			t.Fatalf("empty snapshot must return []: %s %+v", path, items)
		}
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("collection retained a connection")
	}
}
