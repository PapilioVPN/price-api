//go:build integration

package settings_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	bubblesettings "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/httpapi/settings"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestBubbleSettingsHTTPRequiresConfiguredScopeAndOperation(t *testing.T) {
	router, pool, counter := fixture(t)
	for _, endpoint := range []struct {
		method, path string
		mask         uint64
	}{
		{"GET", path("GOLD"), auth.Read}, {"PUT", path("GOLD"), auth.Update}, {"DELETE", path("GOLD"), auth.Delete},
		{"GET", batchPath + "?codes=GOLD", auth.Read}, {"GET", allPath, auth.Read},
	} {
		for _, credentials := range []struct {
			token  string
			status int
		}{{"", 401}, {token(t, "system", 15), 403}, {token(t, scope, 15&^endpoint.mask), 403}} {
			r := httptest.NewRequest(endpoint.method, endpoint.path, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", "Bearer "+credentials.token)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			if w.Code != credentials.status || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("permission gate failed", endpoint.method, endpoint.path, w.Code)
			}
			queries(t, pool, counter, 0)
		}
	}
}

func TestBubbleSettingsHTTPRejectsInvalidBodiesAndBoundsBeforeStorage(t *testing.T) {
	router, pool, counter := fixture(t)
	for _, content := range []string{
		"{}", "null", body + body,
		`{"symbol_codes":["XAU"],"aggregation":"median"}`,
		`{"aggregation":"median","group_priorities":[]}`,
		strings.Replace(body, `"symbol_codes":["XAU"]`, `"symbol_codes":null`, 1),
		strings.Replace(body, `"symbol_codes":["XAU"]`, `"symbol_codes":[null]`, 1),
		strings.Replace(body, `"symbol_codes":["XAU"]`, `"symbol_codes":["XAU","XAU"]`, 1),
		strings.Replace(body, `"aggregation":"median"`, `"aggregation":null`, 1),
		strings.Replace(body, `"aggregation":"median"`, `"aggregation":"other"`, 1),
		strings.Replace(body, `"group_priorities":[{"group_code":"WORLD","priority":0}]`, `"group_priorities":null`, 1),
		strings.Replace(body, `"group_priorities":[{"group_code":"WORLD","priority":0}]`, `"group_priorities":[null]`, 1),
		strings.Replace(body, `"priority":0`, `"priority":null`, 1),
		strings.Replace(body, `,"priority":0`, ``, 1),
		strings.Replace(body, `"priority":0`, `"extra":1,"priority":0`, 1),
		strings.Replace(body, `"priority":0`, `"priority":-1`, 1),
		strings.Replace(body, `"symbol_codes"`, `"code":"GOLD","symbol_codes"`, 1),
	} {
		w := request(t, router, "PUT", path("GOLD"), content, auth.Update)
		if w.Code != 400 {
			t.Fatal("invalid JSON/configuration accepted", content, w.Code, w.Body.String())
		}
		queries(t, pool, counter, 0)
	}
	symbols := make([]string, 101)
	groups := make([]bubblesettings.GroupPriorityRequest, 101)
	for i := range symbols {
		symbols[i] = fmt.Sprintf("X%03d", i)
		groups[i] = bubblesettings.GroupPriorityRequest{GroupCode: fmt.Sprintf("G%03d", i), Priority: new(int32(0))}
	}
	emptySymbols := []string{}
	emptyGroups := []bubblesettings.GroupPriorityRequest{}
	for _, input := range []bubblesettings.SaveRequest{
		{SymbolCodes: &symbols, Aggregation: "median", GroupPriorities: &emptyGroups},
		{SymbolCodes: &emptySymbols, Aggregation: "median", GroupPriorities: &groups},
	} {
		content, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		if w := request(t, router, "PUT", path("GOLD"), string(content), auth.Update); w.Code != 400 {
			t.Fatal("selection bound ignored", w.Code)
		}
		queries(t, pool, counter, 0)
	}
	if w := request(t, router, "PUT", path("GOLD"), strings.Repeat(" ", 8193), auth.Update); w.Code != 413 {
		t.Fatal("body bound ignored", w.Code)
	}
	queries(t, pool, counter, 0)
	for _, target := range []string{batchPath, batchPath + "?codes=", batchPath + "?codes=%20", batchPath + "?" + strings.Repeat("codes=GOLD&", 101), path(strings.Repeat("ط", 56))} {
		if w := request(t, router, "GET", target, "", auth.Read); w.Code != 400 {
			t.Fatal("invalid code/set accepted", target, w.Code)
		}
		queries(t, pool, counter, 0)
	}
	r := httptest.NewRequest("PUT", path("GOLD"), strings.NewReader(body))
	r.Header.Set("Content-Type", "text/plain")
	r.Header.Set("Authorization", "Bearer "+token(t, scope, auth.Update))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	if w.Code != 415 {
		t.Fatal("unsupported content type accepted", w.Code)
	}
	queries(t, pool, counter, 0)
}
