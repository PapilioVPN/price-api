//go:build integration

package settings_test

import (
	"encoding/json"
	"reflect"
	"testing"

	bubbleresponse "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/httpapi/response"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestBubbleSettingsHTTPLifecycleAndReferenceFailures(t *testing.T) {
	router, pool, counter := fixture(t)
	if w := request(t, router, "GET", path("GOLD"), "", auth.Read); w.Code != 404 {
		t.Fatal("missing configuration", w.Code, w.Body.String())
	}
	counter.Count.Store(0)
	w := request(t, router, "PUT", path("GOLD"), body, auth.Update)
	saved := data[bubbleresponse.Settings](t, w)
	if saved.BubbleCode != "GOLD" || saved.CreatedAt.IsZero() || len(saved.SymbolCodes) != 1 || saved.SymbolCodes[0] != "XAU" ||
		len(saved.GroupPriorities) != 1 || saved.GroupPriorities[0].GroupCode != "WORLD" || saved.GroupPriorities[0].Priority != 0 {
		t.Fatal("save lost explicit reference fields", saved)
	}
	queries(t, pool, counter, 5)
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(data[json.RawMessage](t, w), &wire); err != nil || wire["bubble_code"] == nil || wire["BubbleCode"] != nil {
		t.Fatal("persistence model leaked into wire response", err)
	}
	if got := data[bubbleresponse.Settings](t, request(t, router, "GET", path("GOLD"), "", auth.Read)); !reflect.DeepEqual(got, saved) {
		t.Fatal("read changed configuration", got)
	}
	queries(t, pool, counter, 1)
	for _, test := range []struct {
		code, body string
		status     int
	}{
		{"gold", body, 404}, {"INDEPENDENT", body, 404},
		{"GOLD", `{"symbol_codes":["missing"],"aggregation":"median","group_priorities":[]}`, 404},
		{"GOLD", `{"symbol_codes":["OTHER_SYMBOL"],"aggregation":"median","group_priorities":[]}`, 400},
		{"GOLD", `{"symbol_codes":["XAU"],"aggregation":"median","group_priorities":[{"group_code":"world","priority":0}]}`, 404},
	} {
		if w := request(t, router, "PUT", path(test.code), test.body, auth.Update); w.Code != test.status {
			t.Fatal("invalid reference accepted", test.code, w.Code, w.Body.String())
		}
		if got := data[bubbleresponse.Settings](t, request(t, router, "GET", path("GOLD"), "", auth.Read)); !reflect.DeepEqual(got, saved) {
			t.Fatal("failed replacement changed settings", got)
		}
	}
	counter.Count.Store(0)
	replaced := data[bubbleresponse.Settings](t, request(t, router, "PUT", path("GOLD"),
		`{"symbol_codes":[],"aggregation":"max","group_priorities":[]}`, auth.Update))
	if replaced.SymbolCodes == nil || len(replaced.SymbolCodes) != 0 || replaced.GroupPriorities == nil || len(replaced.GroupPriorities) != 0 ||
		replaced.Aggregation != "max" || !replaced.CreatedAt.Equal(saved.CreatedAt) {
		t.Fatal("complete replacement did not clear selection", replaced)
	}
	queries(t, pool, counter, 2)
	// Catalog routing remains available alongside the pricing subresource.
	if w := request(t, router, "GET", "/admin/bubbles/codes/GOLD", "", auth.Read); w.Code != 200 {
		t.Fatal("catalog route shadowed", w.Code, w.Body.String())
	}
	if _, err := pool.Exec(t.Context(), "DELETE FROM assets WHERE code='GOLD'; DELETE FROM bubbles WHERE code='GOLD'"); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	if got := data[bubbleresponse.Settings](t, request(t, router, "GET", path("GOLD"), "", auth.Read)); !reflect.DeepEqual(got, replaced) {
		t.Fatal("independent read lost settings", got)
	}
	queries(t, pool, counter, 1)
	if got := data[bubbleresponse.Settings](t, request(t, router, "DELETE", path("GOLD"), "", auth.Delete)); !reflect.DeepEqual(got, replaced) {
		t.Fatal("delete changed returned settings", got)
	}
	queries(t, pool, counter, 1)
	if w := request(t, router, "DELETE", path("GOLD"), "", auth.Delete); w.Code != 404 {
		t.Fatal("missing delete", w.Code)
	}
}

func TestBubbleSettingsHTTPExactCodesDecodeOnce(t *testing.T) {
	router, pool, counter := fixture(t)
	empty := `{"symbol_codes":[],"aggregation":"median","group_priorities":[]}`
	for _, code := range []string{"طلا/۱۸ +", "%2F", "percent%", "batch", "codes"} {
		if _, err := pool.Exec(t.Context(), "INSERT INTO bubbles(title,code) VALUES('Bubble',$1)", code); err != nil {
			t.Fatal(err)
		}
		counter.Count.Store(0)
		if saved := data[bubbleresponse.Settings](t, request(t, router, "PUT", path(code), empty, auth.Update)); saved.BubbleCode != code {
			t.Fatal("save changed code", saved)
		}
		queries(t, pool, counter, 2)
		if got := data[bubbleresponse.Settings](t, request(t, router, "GET", path(code), "", auth.Read)); got.BubbleCode != code {
			t.Fatal("read decoded code twice", got)
		}
		queries(t, pool, counter, 1)
		if got := data[bubbleresponse.Settings](t, request(t, router, "DELETE", path(code), "", auth.Delete)); got.BubbleCode != code {
			t.Fatal("delete changed code", got)
		}
		queries(t, pool, counter, 1)
	}
}
