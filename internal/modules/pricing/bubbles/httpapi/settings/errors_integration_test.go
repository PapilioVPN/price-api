//go:build integration

package settings_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestBubbleSettingsHTTPDeadlineCancellationAndSanitizedFailures(t *testing.T) {
	router, pool, _ := fixture(t)
	borrowed, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	w := request(t, router, "GET", path("GOLD"), "", auth.Read)
	borrowed.Release()
	if w.Code != 504 || pool.Stat().AcquiredConns() != 0 {
		t.Fatal("deadline ignored or connection retained", w.Code)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r := httptest.NewRequest("GET", path("GOLD"), nil).WithContext(ctx)
	r.Header.Set("Authorization", "Bearer "+token(t, scope, auth.Read))
	w = httptest.NewRecorder()
	router.ServeHTTP(w, r)
	if w.Body.Len() != 0 {
		t.Fatal("canceled request wrote a response", w.Body.String())
	}
	if _, err := pool.Exec(t.Context(), "ALTER TABLE bubble_pricing_settings RENAME TO unavailable"); err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []struct{ method, path string }{
		{"GET", path("GOLD")}, {"PUT", path("GOLD")}, {"DELETE", path("GOLD")},
		{"GET", batchPath + "?codes=GOLD"}, {"GET", allPath},
	} {
		w := request(t, router, endpoint.method, endpoint.path, body, auth.Read|auth.Update|auth.Delete)
		if w.Code != 500 || strings.Contains(w.Body.String(), "bubble_pricing_settings") || strings.Contains(w.Body.String(), "SELECT") {
			t.Fatal("storage error leaked", endpoint, w.Code, w.Body.String())
		}
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("storage failure retained connection")
	}
}
