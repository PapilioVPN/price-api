//go:build integration

package httpapi_test

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"

	assethttp "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/httpapi"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	symbolhttp "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/httpapi"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPSymbolLifecycle(t *testing.T) {
	router, pool, counter, assetID := fixture(t)
	body := fmt.Sprintf(`{"asset_id":%d,"code":"GOLD_GRAM","title":"گرم طلا","currency":"rial","description":"Domestic gram","color":"#abc","icon_url":"/gold.svg","priority":7}`, assetID)
	response := request(t, router, "POST", "/admin/symbols", body, auth.Create)
	created := data[symbolhttp.SymbolResponse](t, response, 201)
	if created.AssetID != assetID || created.Currency != domain.CurrencyRial || !created.IsActive ||
		created.Priority != 7 || created.Description == nil || *created.Description != "Domestic gram" ||
		created.Color == nil || *created.Color != "#abc" || created.IconURL == nil || *created.IconURL != "/gold.svg" ||
		created.CreatedAt.IsZero() || counter.Count.Load() != 1 {
		t.Fatalf("creation lost data/defaults or added queries: %+v queries=%d", created, counter.Count.Load())
	}
	path := "/admin/symbols/" + strconv.FormatInt(created.ID, 10)
	if response.Header().Get("Location") != path {
		t.Fatal("creation did not identify the resource location")
	}
	for _, path := range []string{path, "/admin/symbols/codes/GOLD_GRAM"} {
		counter.Count.Store(0)
		found := data[symbolhttp.SymbolResponse](t, request(t, router, "GET", path, "", auth.Read), 200)
		if found.ID != created.ID || found.AssetID != assetID || counter.Count.Load() != 1 {
			t.Fatalf("single read: %+v queries=%d", found, counter.Count.Load())
		}
	}
	counter.Count.Store(0)
	updated := data[symbolhttp.SymbolResponse](t, request(t, router, "PATCH", path,
		`{"currency":"usd","is_active":false,"priority":0,"description":null,"color":null,"icon_url":null}`, auth.Update), 200)
	if updated.Currency != domain.CurrencyUSD || updated.IsActive || updated.Priority != 0 || updated.Description != nil ||
		updated.Color != nil || updated.IconURL != nil || updated.AssetID != assetID || updated.Title != created.Title ||
		updated.Code != created.Code || !updated.CreatedAt.Equal(created.CreatedAt) || counter.Count.Load() != 1 {
		t.Fatalf("patch lost field presence/identity or added queries: %+v queries=%d", updated, counter.Count.Load())
	}
	updated = data[symbolhttp.SymbolResponse](t, request(t, router, "PATCH", path, `{"description":""}`, auth.Update), 200)
	if updated.Description == nil || *updated.Description != "" || updated.Currency != domain.CurrencyUSD || updated.IsActive {
		t.Fatalf("description-only patch changed omitted fields: %+v", updated)
	}
	if response := request(t, router, "POST", "/admin/symbols", body, auth.Create); response.Code != 409 || strings.Contains(response.Body.String(), "23505") {
		t.Fatalf("duplicate symbol: %d %s", response.Code, response.Body.String())
	}
	if response := request(t, router, "GET", "/admin/symbols/codes/gold_gram", "", auth.Read); response.Code != 404 {
		t.Fatalf("codes must match exactly: %d", response.Code)
	}
	counter.Count.Store(0)
	response = request(t, router, "POST", "/admin/symbols",
		fmt.Sprintf(`{"asset_id":%d,"code":"ORPHAN","title":"Missing asset","currency":"rial"}`, assetID+1000), auth.Create)
	if response.Code != 404 || !strings.Contains(response.Body.String(), "Asset not found") ||
		strings.Contains(response.Body.String(), "23503") || counter.Count.Load() != 1 {
		t.Fatalf("missing parent lost its HTTP contract or added queries: %d %s", response.Code, response.Body.String())
	}
	deleted := data[symbolhttp.SymbolResponse](t, request(t, router, "DELETE", path, "", auth.Delete), 200)
	if deleted.ID != created.ID || deleted.IsActive || deleted.Description == nil {
		t.Fatalf("delete lost removed data: %+v", deleted)
	}
	for _, method := range []string{"GET", "PATCH", "DELETE"} {
		if response := request(t, router, method, path, `{"title":"Missing"}`, auth.Read|auth.Update|auth.Delete); response.Code != 404 {
			t.Fatalf("missing %s: %d %s", method, response.Code, response.Body.String())
		}
	}
	asset := data[assethttp.AssetResponse](t, request(t, router, "GET", fmt.Sprintf("/admin/assets/%d", assetID), "", auth.Read), 200)
	if asset.ID != assetID || pool.Stat().AcquiredConns() != 0 {
		t.Fatal("symbol deletion affected its asset or retained a connection")
	}
}

func TestHTTPSymbolAssetSubresourcesAndCascade(t *testing.T) {
	router, _, counter, assetID := fixture(t)
	other := data[assethttp.AssetResponse](t, request(t, router, "POST", "/admin/assets",
		`{"code":"SILVER","title":"Silver"}`, auth.Create), 201)
	for i, asset := range []int64{assetID, assetID, other.ID} {
		data[symbolhttp.SymbolResponse](t, request(t, router, "POST", "/admin/symbols",
			fmt.Sprintf(`{"asset_id":%d,"code":"QUOTE_%d","title":"Quote","currency":"rial"}`, asset, i), auth.Create), 201)
	}
	childPath := fmt.Sprintf("/admin/assets/%d/symbols", assetID)
	counter.Count.Store(0)
	items := data[[]symbolhttp.SymbolResponse](t, request(t, router, "GET", childPath, "", auth.Read), 200)
	if len(items) != 2 || counter.Count.Load() != 1 {
		t.Fatalf("asset child route: %+v queries=%d", items, counter.Count.Load())
	}
	counter.Count.Store(0)
	data[assethttp.AssetResponse](t, request(t, router, "DELETE", fmt.Sprintf("/admin/assets/%d", assetID), "", auth.Delete), 200)
	if counter.Count.Load() != 1 {
		t.Fatal("asset cascade added storage round trips")
	}
	items = data[[]symbolhttp.SymbolResponse](t, request(t, router, "GET", childPath, "", auth.Read), 200)
	if items == nil || len(items) != 0 {
		t.Fatalf("deleted asset must contribute no symbols: %+v", items)
	}
	if response := request(t, router, "GET", "/admin/symbols/codes/QUOTE_0", "", auth.Read); response.Code != 404 {
		t.Fatalf("asset deletion left its symbol: %d %s", response.Code, response.Body.String())
	}
	items = data[[]symbolhttp.SymbolResponse](t, request(t, router, "GET", fmt.Sprintf("/admin/assets/%d/symbols", other.ID), "", auth.Read), 200)
	if len(items) != 1 || items[0].AssetID != other.ID {
		t.Fatalf("cascade affected another asset's symbols: %+v", items)
	}
}

func TestHTTPSymbolCodeReadsDecodeOnce(t *testing.T) {
	router, _, _, assetID := fixture(t)
	for _, code := range []string{"batch", "codes", "GOLD/18", "%2F", "%", "طلای ۱۸"} {
		created := data[symbolhttp.SymbolResponse](t, request(t, router, "POST", "/admin/symbols",
			fmt.Sprintf(`{"asset_id":%d,"code":%q,"title":"Gold","currency":"rial"}`, assetID, code), auth.Create), 201)
		found := data[symbolhttp.SymbolResponse](t, request(t, router, "GET", "/admin/symbols/codes/"+url.PathEscape(code), "", auth.Read), 200)
		if found.ID != created.ID || found.Code != code {
			t.Fatalf("code changed while decoding: %+v", found)
		}
	}
}
