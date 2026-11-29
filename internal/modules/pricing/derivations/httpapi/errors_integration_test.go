//go:build integration

package httpapi_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestDerivationHTTPDeadlineCancellationAndSanitizedErrors(t *testing.T) {
	router, pool, _ := fixture(t, 1)
	borrowed, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	w := request(t, router, "GET", path("A001"), "", auth.Read)
	borrowed.Release()
	if w.Code != 504 || pool.Stat().AcquiredConns() != 0 {
		t.Fatal("deadline ignored or connection retained", w.Code)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r := httptest.NewRequest("GET", path("A001"), nil).WithContext(ctx)
	r.Header.Set("Authorization", "Bearer "+token(t, scope, auth.Read))
	w = httptest.NewRecorder()
	router.ServeHTTP(w, r)
	if w.Body.Len() != 0 {
		t.Fatal("canceled request wrote a response", w.Body.String())
	}
	if _, err := pool.Exec(t.Context(), "ALTER TABLE asset_derivations RENAME TO unavailable"); err != nil {
		t.Fatal(err)
	}
	for _, route := range []struct{ method, path, body string }{
		{"GET", path("A001"), ""}, {"PUT", path("A001"), body}, {"DELETE", path("A001"), ""},
		{"GET", batchPath + "?codes=A001", ""}, {"PUT", batchPath, batchBody(1)}, {"DELETE", batchPath + "?codes=A001", ""},
		{"GET", allPath, ""}, {"GET", sourcePath("BASE"), ""}, {"GET", sourceBatchPath + "?codes=BASE", ""},
	} {
		w := request(t, router, route.method, route.path, route.body, auth.Read|auth.Update|auth.Delete)
		if w.Code != 500 || strings.Contains(w.Body.String(), "asset_derivations") || strings.Contains(w.Body.String(), "SELECT") {
			t.Fatal("storage failure leaked", route, w.Code, w.Body.String())
		}
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("storage failure retained a connection")
	}
}
