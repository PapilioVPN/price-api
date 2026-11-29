//go:build integration

package httpapi_test

import (
	"reflect"
	"strings"
	"testing"

	api "github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/httpapi"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestDerivationHTTPLifecycleAndIndependentCleanup(t *testing.T) {
	router, pool, counter := fixture(t, 1)
	if w := request(t, router, "GET", path("A001"), "", auth.Read); w.Code != 404 {
		t.Fatal("missing configuration", w.Code, w.Body.String())
	}
	queries(t, pool, counter, 1)
	saved := data[api.Response](t, request(t, router, "PUT", path("A001"), body, auth.Update))
	if saved.AssetCode != "A001" || saved.SourceAssetCode != "BASE" || saved.Multiplier != "4.331802000000000001" ||
		saved.Divisor != "1" || saved.RoundingIncrement != 1000 || saved.CreatedAt.IsZero() {
		t.Fatal("save excluded inactive definitions or changed fields", saved)
	}
	queries(t, pool, counter, 2)
	got := data[api.Response](t, request(t, router, "GET", path("A001"), "", auth.Read))
	if !reflect.DeepEqual(got, saved) {
		t.Fatal("single read changed configuration", got)
	}
	queries(t, pool, counter, 1)
	for _, test := range []struct{ code, body string }{
		{"a001", body}, {"A001", strings.Replace(body, `"BASE"`, `"base"`, 1)},
	} {
		if w := request(t, router, "PUT", path(test.code), test.body, auth.Update); w.Code != 404 {
			t.Fatal("missing exact reference accepted", w.Code, w.Body.String())
		}
		queries(t, pool, counter, 1)
	}
	if after := data[api.Response](t, request(t, router, "GET", path("A001"), "", auth.Read)); !reflect.DeepEqual(after, saved) {
		t.Fatal("rejected replacement changed settings", after)
	}
	queries(t, pool, counter, 1)
	replaced := data[api.Response](t, request(t, router, "PUT", path("A001"),
		`{"source_asset_code":"OTHER","multiplier":"1","divisor":"31.1034768","rounding_increment":9007199254740993}`, auth.Update))
	if replaced.SourceAssetCode != "OTHER" || replaced.Multiplier != "1" || replaced.Divisor != "31.1034768" ||
		replaced.RoundingIncrement != 9007199254740993 || !replaced.CreatedAt.Equal(saved.CreatedAt) {
		t.Fatal("full replacement or int64 precision", replaced)
	}
	queries(t, pool, counter, 2)
	if _, err := pool.Exec(t.Context(), "DELETE FROM assets"); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	if after := data[api.Response](t, request(t, router, "GET", path("A001"), "", auth.Read)); !reflect.DeepEqual(after, replaced) {
		t.Fatal("catalog deletion hid independent settings", after)
	}
	queries(t, pool, counter, 1)
	deleted := data[api.Response](t, request(t, router, "DELETE", path("A001"), "", auth.Delete))
	if !reflect.DeepEqual(deleted, replaced) {
		t.Fatal("delete returned another configuration", deleted)
	}
	queries(t, pool, counter, 1)
	if w := request(t, router, "DELETE", path("A001"), "", auth.Delete); w.Code != 404 {
		t.Fatal("repeat delete", w.Code)
	}
	queries(t, pool, counter, 1)
	if empty := data[[]api.Response](t, request(t, router, "GET", allPath, "", auth.Read)); empty == nil || len(empty) != 0 {
		t.Fatal("empty snapshot must be an array", empty)
	}
}

func TestDerivationHTTPExactEncodedCodes(t *testing.T) {
	router, pool, counter := fixture(t, 1)
	for _, code := range []string{"Gold/18 + 100%", "Gold%2F18"} {
		if _, err := pool.Exec(t.Context(), "INSERT INTO assets(title,code) VALUES('Encoded',$1)", code); err != nil {
			t.Fatal(err)
		}
		counter.Count.Store(0)
		saved := data[api.Response](t, request(t, router, "PUT", path(code), body, auth.Update))
		if saved.AssetCode != code {
			t.Fatal("destination code changed", saved)
		}
		queries(t, pool, counter, 2)
		got := data[api.Response](t, request(t, router, "GET", path(code), "", auth.Read))
		if !reflect.DeepEqual(got, saved) {
			t.Fatal("encoded destination read", got)
		}
		queries(t, pool, counter, 1)
		content := strings.Replace(body, `"BASE"`, `"`+code+`"`, 1)
		data[api.Response](t, request(t, router, "PUT", path("A001"), content, auth.Update))
		queries(t, pool, counter, 2)
		dependents := data[[]api.Response](t, request(t, router, "GET", sourcePath(code), "", auth.Read))
		if len(dependents) != 1 || dependents[0].AssetCode != "A001" || dependents[0].SourceAssetCode != code {
			t.Fatal("source code decoded incorrectly", dependents)
		}
		queries(t, pool, counter, 1)
	}
}
