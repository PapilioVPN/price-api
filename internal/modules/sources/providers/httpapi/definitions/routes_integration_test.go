//go:build integration

package definitions_test

import (
	"net/http/httptest"
	"testing"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPProviderConfiguredScopeAndOperationMasks(t *testing.T) {
	router, pool, counter, _ := fixture(t)
	for _, test := range []struct {
		method, path string
		mask         uint64
	}{
		{"POST", "/admin/providers", auth.Create},
		{"PATCH", "/admin/providers/0", auth.Update},
		{"DELETE", "/admin/providers/0", auth.Delete},
		{"GET", "/admin/providers/0", auth.Read},
		{"GET", "/admin/providers/codes/%20", auth.Read},
		{"GET", "/admin/providers?page=0", auth.Read},
		{"GET", "/admin/providers/batch?ids=0", auth.Read},
		{"GET", "/admin/providers/codes?codes=%20", auth.Read},
		{"GET", "/admin/source-groups/0/providers", auth.Read},
		{"GET", "/admin/source-groups/batch/providers?ids=0", auth.Read},
	} {
		t.Run(test.method+test.path, func(t *testing.T) {
			for _, credentials := range []struct {
				value  string
				status int
			}{
				{"", 401},
				{token(t, "system", 15), 403},
				{token(t, "source-pricing", 15&^test.mask), 403},
				{token(t, "source-pricing", test.mask), 400},
			} {
				req := httptest.NewRequest(test.method, test.path, nil)
				if credentials.value != "" {
					req.Header.Set("Authorization", "Bearer "+credentials.value)
				}
				response := httptest.NewRecorder()
				// Authorized requests still reject invalid input before storage I/O.
				if test.method == "POST" {
					req.Header.Set("Content-Type", "application/json")
				}
				router.ServeHTTP(response, req)
				if response.Code != credentials.status || counter.Count.Load() != 0 {
					t.Fatalf("scope/mask: status=%d want=%d queries=%d body=%s", response.Code, credentials.status, counter.Count.Load(), response.Body.String())
				}
			}
		})
	}
	for _, path := range []string{"/admin/providers/batch", "/admin/providers/codes", "/admin/source-groups/batch/providers"} {
		if response := request(t, router, "GET", path, "", auth.Read); response.Code != 400 {
			t.Fatalf("missing set: %d %s", response.Code, response.Body.String())
		}
	}
	response := request(t, router, "PUT", "/admin/providers/1", "", 15)
	if response.Code != 405 {
		t.Fatalf("unsupported method: %d %s", response.Code, response.Body.String())
	}
	if counter.Count.Load() != 0 || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("invalid requests reached storage: %d", counter.Count.Load())
	}
}
