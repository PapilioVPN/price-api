//go:build integration

package httpapi_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	settingshttp "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/httpapi"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPPricingSettingsLifecycle(t *testing.T) {
	router, pool, counter, assetID := fixture(t)
	if response := request(t, router, "GET", "/admin/pricing/settings", "", auth.Read); response.Code != 404 {
		t.Fatalf("missing global configuration: %d %s", response.Code, response.Body.String())
	}
	counter.Count.Store(0)
	saved := data[settingshttp.SettingsResponse](t, request(t, router, "PUT", "/admin/pricing/settings", globalBody, auth.Update), 200)
	if saved.EngineEnabled || saved.EngineInterval != "5s" || saved.MaxConcurrentFetches != 8 || saved.CreatedAt.IsZero() || counter.Count.Load() != 1 {
		t.Fatalf("global save: %+v queries=%d", saved, counter.Count.Load())
	}
	counter.Count.Store(0)
	got := data[settingshttp.SettingsResponse](t, request(t, router, "GET", "/admin/pricing/settings", "", auth.Read), 200)
	if !reflect.DeepEqual(got, saved) || counter.Count.Load() != 1 {
		t.Fatalf("global read: %+v queries=%d", got, counter.Count.Load())
	}
	updated := data[settingshttp.SettingsResponse](t, request(t, router, "PUT", "/admin/pricing/settings",
		`{"engine_enabled":true,"engine_interval":"17s","max_concurrent_fetches":3}`, auth.Update), 200)
	if !updated.EngineEnabled || updated.EngineInterval != "17s" || updated.MaxConcurrentFetches != 3 || !updated.CreatedAt.Equal(saved.CreatedAt) {
		t.Fatalf("global replacement: %+v", updated)
	}
	path := assetPath(assetID)
	if response := request(t, router, "GET", path, "", auth.Read); response.Code != 404 {
		t.Fatalf("missing asset configuration: %d %s", response.Code, response.Body.String())
	}
	counter.Count.Store(0)
	asset := data[settingshttp.AssetSettingsResponse](t, request(t, router, "PUT", path, assetBody, auth.Update), 200)
	if asset.AssetID != assetID || asset.IsActive || asset.Interval != "11s" || asset.Aggregation != "third_quartile" || len(asset.GroupPriorities) != 2 ||
		asset.GroupPriorities[0].GroupCode != "LOCAL/نقد" || asset.GroupPriorities[0].Priority != 20 || asset.GroupPriorities[1].Priority != 0 || counter.Count.Load() != 2 {
		t.Fatalf("asset save lost priorities/order/false: %+v queries=%d", asset, counter.Count.Load())
	}
	counter.Count.Store(0)
	read := data[settingshttp.AssetSettingsResponse](t, request(t, router, "GET", path, "", auth.Read), 200)
	if !reflect.DeepEqual(asset, read) || counter.Count.Load() != 1 {
		t.Fatalf("asset read: %+v queries=%d", read, counter.Count.Load())
	}
	for _, test := range []struct{ path, body string }{
		{assetPath(999999), assetBody}, {path, strings.Replace(assetBody, "WORLD", "world", 1)},
	} {
		if response := request(t, router, "PUT", test.path, test.body, auth.Update); response.Code != 404 {
			t.Fatalf("missing parent/group: %d %s", response.Code, response.Body.String())
		}
	}
	if after := data[settingshttp.AssetSettingsResponse](t, request(t, router, "GET", path, "", auth.Read), 200); !reflect.DeepEqual(after, asset) {
		t.Fatal("failed group replacement changed the stored settings")
	}
	counter.Count.Store(0)
	replaced := data[settingshttp.AssetSettingsResponse](t, request(t, router, "PUT", path,
		`{"is_active":true,"interval":"1m","aggregation":"mean","group_priorities":[]}`, auth.Update), 200)
	if !replaced.IsActive || replaced.Interval != "1m0s" || replaced.Aggregation != "mean" || replaced.GroupPriorities == nil || len(replaced.GroupPriorities) != 0 ||
		!replaced.CreatedAt.Equal(asset.CreatedAt) || counter.Count.Load() != 1 {
		t.Fatalf("clear/replace: %+v queries=%d", replaced, counter.Count.Load())
	}
	counter.Count.Store(0)
	deleted := data[settingshttp.AssetSettingsResponse](t, request(t, router, "DELETE", path, "", auth.Delete), 200)
	if !reflect.DeepEqual(deleted, replaced) || counter.Count.Load() != 1 {
		t.Fatalf("delete: %+v queries=%d", deleted, counter.Count.Load())
	}
	if response := request(t, router, "DELETE", path, "", auth.Delete); response.Code != 404 {
		t.Fatalf("delete absent settings: %d", response.Code)
	}
	// Existing catalog routes remain mounted and deletion of settings preserves the asset.
	parent := request(t, router, "GET", fmt.Sprintf("/admin/assets/%d", assetID), "", auth.Read)
	if parent.Code != 200 || !strings.Contains(parent.Body.String(), `"code":"GOLD"`) {
		t.Fatalf("settings deletion changed the catalog asset: %d %s", parent.Code, parent.Body.String())
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("HTTP operation retained a connection")
	}
}
