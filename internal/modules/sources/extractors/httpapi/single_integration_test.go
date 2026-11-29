//go:build integration

package httpapi_test

import (
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"

	extractorhttp "github.com/PapilioVPN/price-api/internal/modules/sources/extractors/httpapi"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func createBody(fetcherID, symbolID int64, code string) string {
	return fmt.Sprintf(`{"fetcher_id":%d,"symbol_id":%d,"code":%q,"title":"نگاشت طلا","format":"json","fields":{"price":{"path":"$.gold.price","on_missing":"error"},"buy_price":{"path":"$.gold.buy","on_missing":"market_closed"},"sell_price":{"path":"$.gold.sell","on_missing":"error"},"fee":{"path":"$.gold.fee","on_missing":"omit"}}}`, fetcherID, symbolID, code)
}

func TestHTTPExtractorLifecycle(t *testing.T) {
	router, pool, counter, fetcherID, symbolID := fixture(t)
	body := createBody(fetcherID, symbolID, "GOLD_QUOTE")
	response := request(t, router, "POST", "/admin/extractors", body, auth.Create)
	created := data[extractorhttp.ExtractorResponse](t, response, 201)
	path := "/admin/extractors/" + strconv.FormatInt(created.ID, 10)
	if created.ID <= 0 || created.FetcherID != fetcherID || created.SymbolID != symbolID || !created.IsActive ||
		created.Format != "json" || created.Fields.Price == nil || created.Fields.Price.Path != "$.gold.price" ||
		created.Fields.BuyPrice == nil || created.Fields.BuyPrice.OnMissing != "market_closed" ||
		created.Fields.SellPrice == nil || created.Fields.Fee == nil || created.Fields.Fee.OnMissing != "omit" ||
		created.CreatedAt.IsZero() || response.Header().Get("Location") != path || response.Header().Get("Cache-Control") != "no-store" || counter.Count.Load() != 1 {
		t.Fatalf("creation lost paths/policies/defaults: %+v queries=%d", created, counter.Count.Load())
	}
	for _, lookup := range []string{path, "/admin/extractors/codes/GOLD_QUOTE"} {
		counter.Count.Store(0)
		got := data[extractorhttp.ExtractorResponse](t, request(t, router, "GET", lookup, "", auth.Read), 200)
		if !reflect.DeepEqual(got, created) || counter.Count.Load() != 1 {
			t.Fatalf("single read: %+v queries=%d", got, counter.Count.Load())
		}
	}
	counter.Count.Store(0)
	updated := data[extractorhttp.ExtractorResponse](t, request(t, router, "PATCH", path, `{"title":"Updated","is_active":false}`, auth.Update), 200)
	if updated.Title != "Updated" || updated.IsActive || !reflect.DeepEqual(updated.Fields, created.Fields) || updated.Format != created.Format || counter.Count.Load() != 1 {
		t.Fatalf("patch lost omission/false: %+v queries=%d", updated, counter.Count.Load())
	}
	counter.Count.Store(0)
	updated = data[extractorhttp.ExtractorResponse](t, request(t, router, "PATCH", path,
		`{"format":"xml","fields":{"price":{"path":"/quotes/gold/@price","on_missing":"error"},"fee":null}}`, auth.Update), 200)
	if updated.Format != "xml" || updated.Fields.Price == nil || updated.Fields.Price.Path != "/quotes/gold/@price" ||
		updated.Fields.BuyPrice != nil || updated.Fields.SellPrice != nil || updated.Fields.Fee != nil || updated.IsActive ||
		updated.Code != created.Code || updated.FetcherID != fetcherID || updated.SymbolID != symbolID ||
		!updated.CreatedAt.Equal(created.CreatedAt) || counter.Count.Load() != 1 {
		t.Fatalf("replacement merged old mappings or changed identity: %+v queries=%d", updated, counter.Count.Load())
	}
	for _, test := range []struct {
		body   string
		status int
	}{
		{body, 409}, {createBody(999999, symbolID, "MISSING_FETCHER"), 404}, {createBody(fetcherID, 999999, "MISSING_SYMBOL"), 404},
	} {
		if got := request(t, router, "POST", "/admin/extractors", test.body, auth.Create); got.Code != test.status {
			t.Fatalf("creation error: %d %s", got.Code, got.Body.String())
		}
	}
	otherBody := strings.TrimSuffix(createBody(fetcherID, symbolID, "gold_quote"), "}") + `,"is_active":false}`
	other := data[extractorhttp.ExtractorResponse](t, request(t, router, "POST", "/admin/extractors", otherBody, auth.Create), 201)
	if other.IsActive || other.ID == created.ID {
		t.Fatalf("explicit false/case-sensitive code lost: %+v", other)
	}
	counter.Count.Store(0)
	deleted := data[extractorhttp.ExtractorResponse](t, request(t, router, "DELETE", path, "", auth.Delete), 200)
	if !reflect.DeepEqual(deleted, updated) || counter.Count.Load() != 1 {
		t.Fatalf("delete: %+v queries=%d", deleted, counter.Count.Load())
	}
	for _, method := range []string{"GET", "PATCH", "DELETE"} {
		if got := request(t, router, method, path, `{"title":"Missing"}`, 15); got.Code != 404 {
			t.Fatalf("missing %s: %d %s", method, got.Code, got.Body.String())
		}
	}
	// Existing parent resources coexist with extractor subresources and remain intact.
	data[map[string]any](t, request(t, router, "GET", fmt.Sprintf("/admin/fetchers/%d", fetcherID), "", auth.Read), 200)
	data[map[string]any](t, request(t, router, "GET", fmt.Sprintf("/admin/symbols/%d", symbolID), "", auth.Read), 200)
	data[map[string]any](t, request(t, router, "DELETE", fmt.Sprintf("/admin/symbols/%d", symbolID), "", auth.Delete), 200)
	if got := request(t, router, "GET", fmt.Sprintf("/admin/extractors/%d", other.ID), "", auth.Read); got.Code != 404 {
		t.Fatalf("symbol cascade left extractor: %d", got.Code)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("HTTP operation retained a connection")
	}
}

func TestHTTPExtractorCodesDecodeOnce(t *testing.T) {
	router, _, _, fetcherID, symbolID := fixture(t)
	for _, code := range []string{"batch", "codes", "GOLD/18", "%2F", "%", "طلای ۱۸"} {
		created := data[extractorhttp.ExtractorResponse](t, request(t, router, "POST", "/admin/extractors", createBody(fetcherID, symbolID, code), auth.Create), 201)
		got := data[extractorhttp.ExtractorResponse](t, request(t, router, "GET", "/admin/extractors/codes/"+url.PathEscape(code), "", auth.Read), 200)
		if got.ID != created.ID || got.Code != code {
			t.Fatalf("code changed: %+v", got)
		}
	}
}

func TestHTTPExtractorInvalidBodiesBeforeStorage(t *testing.T) {
	router, _, counter, fetcherID, symbolID := fixture(t)
	valid := createBody(fetcherID, symbolID, "GOLD")
	for _, body := range []string{`{}`, `null`, `{} {}`, strings.TrimSuffix(valid, "}") + `,"unknown":true}`,
		strings.TrimSuffix(valid, "}") + `,"is_active":null}`, strings.Replace(valid, `"on_missing":"error"`, `"on_missing":"skip"`, 1),
		strings.Replace(valid, `"path":"$.gold.price"`, `"path":"$.gold["`, 1),
		strings.Replace(valid, `"path":"$.gold.price"`, `"path":"$.gold.price","unknown":true`, 1),
	} {
		if got := request(t, router, "POST", "/admin/extractors", body, auth.Create); got.Code != 400 || counter.Count.Load() != 0 {
			t.Fatalf("invalid create reached SQL: %d queries=%d %s", got.Code, counter.Count.Load(), got.Body.String())
		}
	}
	for _, body := range []string{`{}`, `null`, `{"code":"NEW"}`, `{"fetcher_id":1}`, `{"symbol_id":1}`, `{"is_active":null}`,
		`{"format":null}`, `{"fields":null}`, `{"format":"xml"}`, `{"fields":{}}`, `{"format":"json","fields":{}}`,
		`{"format":"json","fields":{"unknown":{}}}`, `{"format":"json","fields":{"price":{"path":"$.gold.price","on_missing":"error","unknown":true}}}`} {
		if got := request(t, router, "PATCH", "/admin/extractors/1", body, auth.Update); got.Code != 400 || counter.Count.Load() != 0 {
			t.Fatalf("invalid patch reached SQL: %d queries=%d %s", got.Code, counter.Count.Load(), got.Body.String())
		}
	}
	if got := request(t, router, "POST", "/admin/extractors", `{"title":"`+strings.Repeat("a", 1100)+`"}`, auth.Create); got.Code != 413 || counter.Count.Load() != 0 {
		t.Fatalf("body bound: %d", got.Code)
	}
}
