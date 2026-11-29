//go:build integration

package httpapi_test

import (
	"net/http/httptest"
	"testing"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPPricingSettingsConfiguredScopeAndOperationMasks(t *testing.T) {
	router, _, counter, _ := fixture(t)
	for _, test := range []struct {
		method, path string
		mask         uint64
		status       int
		queries      int64
	}{
		{"GET", "/admin/pricing/settings", auth.Read, 404, 1},
		{"PUT", "/admin/pricing/settings", auth.Update, 400, 0},
		{"GET", "/admin/assets/0/pricing-settings", auth.Read, 400, 0},
		{"PUT", "/admin/assets/0/pricing-settings", auth.Update, 400, 0},
		{"DELETE", "/admin/assets/0/pricing-settings", auth.Delete, 400, 0},
		{"GET", "/admin/assets/batch/pricing-settings?ids=0", auth.Read, 400, 0},
		{"GET", "/admin/pricing/asset-settings", auth.Read, 200, 1},
		{"GET", "/admin/pricing/asset-settings/active", auth.Read, 200, 1},
	} {
		for _, credentials := range []struct {
			value  string
			status int
		}{
			{"", 401}, {token(t, "system", 15), 403},
			{token(t, "source-pricing", 15&^test.mask), 403}, {token(t, "source-pricing", test.mask), test.status},
		} {
			counter.Count.Store(0)
			req := httptest.NewRequest(test.method, test.path, nil)
			req.Header.Set("Content-Type", "application/json")
			if credentials.value != "" {
				req.Header.Set("Authorization", "Bearer "+credentials.value)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			wantQueries := int64(0)
			if credentials.status == test.status {
				wantQueries = test.queries
			}
			if response.Code != credentials.status || counter.Count.Load() != wantQueries || response.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("%s %s: status=%d want=%d queries=%d want=%d", test.method, test.path, response.Code, credentials.status, counter.Count.Load(), wantQueries)
			}
		}
	}
	for _, test := range []struct{ method, path string }{
		{"POST", "/admin/pricing/settings"}, {"DELETE", "/admin/pricing/settings"}, {"PATCH", "/admin/assets/1/pricing-settings"},
	} {
		if response := request(t, router, test.method, test.path, "", 15); response.Code != 405 {
			t.Fatalf("unsupported method: %d %s", response.Code, response.Body.String())
		}
	}
}
