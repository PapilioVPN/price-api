//go:build integration

package definitions_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPProviderCancellationAndDeadlineDoNotWrite(t *testing.T) {
	router, pool, _, groupID := fixture(t)
	for _, canceled := range []bool{false, true} {
		ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
		if canceled {
			cancel()
			ctx, cancel = context.WithCancel(t.Context())
			cancel()
		}
		req := httptest.NewRequest("POST", "/admin/providers", strings.NewReader(fmt.Sprintf(`{"group_id":%d,"code":"STOPPED","title":"Stopped"}`, groupID))).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token(t, "source-pricing", auth.Create))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		cancel()
		if !canceled && response.Code != 504 {
			t.Fatalf("deadline status: %d %s", response.Code, response.Body.String())
		}
	}
	var count int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM providers").Scan(&count); err != nil || count != 0 || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("interrupted HTTP mutation persisted or retained a connection: %d, %v", count, err)
	}
}

func TestHTTPProviderConfiguredTimeoutReleasesPoolWait(t *testing.T) {
	router, pool, _, _ := fixture(t)
	connection, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Release()
	response := request(t, router, "GET", "/admin/providers/1", "", auth.Read)
	if response.Code != 504 || !strings.Contains(response.Body.String(), "Request timed out") {
		t.Fatalf("configured deadline did not cancel acquisition: %d %s", response.Code, response.Body.String())
	}
	connection.Release()
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("timed-out request retained a connection")
	}
}

func TestHTTPProviderStorageErrorsAreSanitized(t *testing.T) {
	router, pool, _, _ := fixture(t)
	if _, err := pool.Exec(t.Context(), "ALTER TABLE providers RENAME COLUMN title TO unavailable_title"); err != nil {
		t.Fatal(err)
	}
	response := request(t, router, "GET", "/admin/providers/1", "", auth.Read)
	if response.Code != 500 || strings.Contains(response.Body.String(), "relation") || !strings.Contains(response.Body.String(), "Internal server error") {
		t.Fatalf("native storage error leaked into the response: %d %s", response.Code, response.Body.String())
	}
}

func TestHTTPProviderRequestBounds(t *testing.T) {
	router, _, counter, _ := fixture(t)
	for _, path := range []string{
		"/admin/providers?page=0", "/admin/providers?page=-1", "/admin/providers?page=invalid",
		"/admin/providers?per_page=0", "/admin/providers?per_page=-1", "/admin/providers?per_page=101",
		"/admin/providers?page=9223372036854775808", "/admin/providers?page=9223372036854775807&per_page=2",
		"/admin/providers?limit=1", "/admin/providers?offset=0", "/admin/providers?is_active=invalid",
		"/admin/providers?group_id=0", "/admin/providers?group_id=invalid",
		"/admin/providers/batch?ids=1&ids=0", "/admin/providers/codes?codes=%20",
		"/admin/providers/batch?ids=1" + strings.Repeat("&ids=1", 100),
		"/admin/providers/codes?codes=P" + strings.Repeat("&codes=P", 100),
		"/admin/source-groups/batch/providers?ids=1" + strings.Repeat("&ids=1", 100),
		"/admin/source-groups/batch/providers?ids=0",
	} {
		response := request(t, router, "GET", path, "", auth.Read)
		if response.Code != 400 || counter.Count.Load() != 0 {
			t.Fatalf("invalid bounds reached storage: %s status=%d queries=%d body=%s", path, response.Code, counter.Count.Load(), response.Body.String())
		}
	}
	req := httptest.NewRequest("POST", "/admin/providers", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("Authorization", "Bearer "+token(t, "source-pricing", auth.Create))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	if response.Code != 415 || counter.Count.Load() != 0 {
		t.Fatalf("unsupported media reached storage: %d", response.Code)
	}
}
