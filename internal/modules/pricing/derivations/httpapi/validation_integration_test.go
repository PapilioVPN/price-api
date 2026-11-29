//go:build integration

package httpapi_test

import (
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	api "github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/httpapi"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestDerivationHTTPPermissions(t *testing.T) {
	router, pool, counter := fixture(t, 1)
	for _, route := range []struct {
		method, path string
		mask         uint64
	}{
		{"GET", path("A001"), auth.Read}, {"PUT", path("A001"), auth.Update}, {"DELETE", path("A001"), auth.Delete},
		{"GET", batchPath + "?codes=A001", auth.Read}, {"PUT", batchPath, auth.Update}, {"DELETE", batchPath + "?codes=A001", auth.Delete},
		{"GET", allPath, auth.Read}, {"GET", sourcePath("BASE"), auth.Read}, {"GET", sourceBatchPath + "?codes=BASE", auth.Read},
	} {
		for _, credentials := range []struct {
			value string
			want  int
		}{{"", 401}, {token(t, "system", 15), 403}, {token(t, scope, 15&^route.mask), 403}} {
			r := httptest.NewRequest(route.method, route.path, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", "Bearer "+credentials.value)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			if w.Code != credentials.want || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("permission or route registration", route, w.Code, w.Body.String())
			}
			queries(t, pool, counter, 0)
		}
	}
}

func TestDerivationHTTPStrictBodiesAndBounds(t *testing.T) {
	router, pool, counter := fixture(t, 2)
	for _, invalid := range []string{
		`{}`, `null`, `[]`, body + body,
		strings.Replace(body, `"BASE"`, `null`, 1),
		strings.Replace(body, `"BASE"`, `"A001"`, 1),
		strings.Replace(body, `"4.331802000000000001"`, `4.331802`, 1),
		strings.Replace(body, `"4.331802000000000001"`, `null`, 1),
		strings.Replace(body, `"4.331802000000000001"`, `"price * 2"`, 1),
		strings.Replace(body, `"divisor":"1"`, `"divisor":"0"`, 1),
		strings.Replace(body, `"divisor":"1"`, `"divisor":null`, 1),
		strings.Replace(body, `,"rounding_increment":1000`, ``, 1),
		strings.Replace(body, `"rounding_increment":1000`, `"rounding_increment":null`, 1),
		strings.Replace(body, `"rounding_increment":1000`, `"rounding_increment":0`, 1),
		strings.Replace(body, `"rounding_increment":1000`, `"rounding_increment":1.5`, 1),
		strings.Replace(body, `"rounding_increment":1000`, `"rounding_increment":9223372036854775808`, 1),
		strings.Replace(body, `{`, `{"asset_code":"A001",`, 1),
		strings.Replace(body, `{`, `{"created_at":"2020-01-01T00:00:00Z",`, 1),
	} {
		if w := request(t, router, "PUT", path("A001"), invalid, auth.Update); w.Code != 400 {
			t.Fatal("invalid scalar body accepted", invalid, w.Code, w.Body.String())
		}
		queries(t, pool, counter, 0)
	}
	for _, invalid := range []string{
		`{}`, `null`, `[]`, `{"items":null}`, `{"items":[]}`, `{"items":[null]}`, batchBody(101),
		strings.Replace(batchBody(1), `{"asset_code"`, `{"unknown":true,"asset_code"`, 1),
		strings.Replace(batchBody(1), `,"rounding_increment":1000`, ``, 1),
		strings.Replace(batchBody(1), `"rounding_increment":1000`, `"rounding_increment":null`, 1),
	} {
		if w := request(t, router, "PUT", batchPath, invalid, auth.Update); w.Code != 400 {
			t.Fatal("invalid batch body accepted", w.Code, w.Body.String())
		}
		queries(t, pool, counter, 0)
	}
	for _, endpoint := range []string{batchPath, sourceBatchPath} {
		for _, query := range []string{"", "?codes=%20", "?" + strings.Repeat("codes=A001&", 101)} {
			if w := request(t, router, "GET", endpoint+query, "", auth.Read); w.Code != 400 {
				t.Fatal("invalid read set accepted", w.Code, w.Body.String())
			}
			queries(t, pool, counter, 0)
		}
	}
	if w := request(t, router, "DELETE", batchPath, "", auth.Delete); w.Code != 400 {
		t.Fatal("empty delete set accepted", w.Code)
	}
	queries(t, pool, counter, 0)
	for _, endpoint := range []string{path("A001"), batchPath} {
		if w := request(t, router, "PUT", endpoint, strings.Repeat(" ", 65537), auth.Update); w.Code != 413 {
			t.Fatal("body bound ignored", w.Code)
		}
		queries(t, pool, counter, 0)
		r := httptest.NewRequest("PUT", endpoint, strings.NewReader(body))
		r.Header.Set("Content-Type", "text/plain")
		r.Header.Set("Authorization", "Bearer "+token(t, scope, auth.Update))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != 415 {
			t.Fatal("unsupported content type accepted", w.Code)
		}
		queries(t, pool, counter, 0)
	}
}

func TestDerivationHTTPFailedBatchPreservesSavedSettings(t *testing.T) {
	router, pool, counter := fixture(t, 2)
	data[[]api.Response](t, request(t, router, "PUT", batchPath, batchBody(2), auth.Update))
	queries(t, pool, counter, 2)
	before := data[[]api.Response](t, request(t, router, "GET", allPath, "", auth.Read))
	queries(t, pool, counter, 1)
	for _, test := range []struct {
		body    string
		status  int
		queries int64
	}{
		{strings.Replace(batchBody(2), `"A002"`, `"A001"`, 1), 400, 0},
		{`{"items":[{"asset_code":"A001","source_asset_code":"OTHER","multiplier":"1","divisor":"1","rounding_increment":1},
		{"asset_code":"A002","source_asset_code":"BASE","multiplier":"1","divisor":"0","rounding_increment":1}]}`, 400, 0},
		{strings.Replace(batchBody(2), `"A002"`, `"a002"`, 1), 404, 1},
		{strings.ReplaceAll(batchBody(2), `"BASE"`, `"missing"`), 404, 1},
	} {
		if w := request(t, router, "PUT", batchPath, test.body, auth.Update); w.Code != test.status {
			t.Fatal("invalid replacement accepted", w.Code, w.Body.String())
		}
		queries(t, pool, counter, test.queries)
		after := data[[]api.Response](t, request(t, router, "GET", allPath, "", auth.Read))
		if !reflect.DeepEqual(after, before) {
			t.Fatal("failed collection changed saved settings", after)
		}
		queries(t, pool, counter, 1)
	}
}
