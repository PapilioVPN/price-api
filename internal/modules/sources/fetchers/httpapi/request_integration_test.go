//go:build integration

package httpapi_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPFetcherCancellationAndDeadlineDoNotWrite(t *testing.T) {
	router, pool, _, providerID := fixture(t)
	for _, canceled := range []bool{false, true} {
		ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
		if canceled {
			cancel()
			ctx, cancel = context.WithCancel(t.Context())
			cancel()
		}
		req := httptest.NewRequest("POST", "/admin/fetchers", strings.NewReader(createBody(providerID, "STOPPED"))).WithContext(ctx)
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
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM fetchers").Scan(&count); err != nil || count != 0 || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("interrupted HTTP mutation persisted or retained a connection: %d, %v", count, err)
	}
}

func TestHTTPFetcherConfiguredTimeoutReleasesPoolWait(t *testing.T) {
	router, pool, _, _ := fixture(t)
	connection, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Release()
	response := request(t, router, "GET", "/admin/fetchers/1", "", auth.Read)
	if response.Code != 504 || !strings.Contains(response.Body.String(), "Request timed out") {
		t.Fatalf("configured deadline did not cancel acquisition: %d %s", response.Code, response.Body.String())
	}
	connection.Release()
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("timed-out request retained a connection")
	}
}

func TestHTTPFetcherStorageErrorsAreSanitized(t *testing.T) {
	router, pool, _, _ := fixture(t)
	if _, err := pool.Exec(t.Context(), "ALTER TABLE fetchers RENAME COLUMN title TO unavailable_title"); err != nil {
		t.Fatal(err)
	}
	response := request(t, router, "GET", "/admin/fetchers/1", "", auth.Read)
	if response.Code != 500 || strings.Contains(response.Body.String(), "relation") || !strings.Contains(response.Body.String(), "Internal server error") {
		t.Fatalf("native storage error leaked into the response: %d %s", response.Code, response.Body.String())
	}
}

func TestHTTPFetcherRequestBounds(t *testing.T) {
	router, _, counter, _ := fixture(t)
	for _, path := range []string{
		"/admin/fetchers?page=0", "/admin/fetchers?page=-1", "/admin/fetchers?page=invalid",
		"/admin/fetchers?per_page=0", "/admin/fetchers?per_page=-1", "/admin/fetchers?per_page=101",
		"/admin/fetchers?page=9223372036854775808", "/admin/fetchers?page=9223372036854775807&per_page=2",
		"/admin/fetchers?limit=1", "/admin/fetchers?offset=0", "/admin/fetchers?is_active=invalid",
		"/admin/fetchers?provider_id=0", "/admin/fetchers?provider_id=invalid",
		"/admin/fetchers/batch?ids=1&ids=0", "/admin/fetchers/codes?codes=%20",
		"/admin/fetchers/batch?ids=1" + strings.Repeat("&ids=1", 100),
		"/admin/fetchers/codes?codes=P" + strings.Repeat("&codes=P", 100),
		"/admin/providers/batch/fetchers?ids=1" + strings.Repeat("&ids=1", 100),
		"/admin/providers/batch/fetchers?ids=0",
	} {
		response := request(t, router, "GET", path, "", auth.Read)
		if response.Code != 400 || counter.Count.Load() != 0 {
			t.Fatalf("invalid bounds reached storage: %s status=%d queries=%d body=%s", path, response.Code, counter.Count.Load(), response.Body.String())
		}
	}
	req := httptest.NewRequest("POST", "/admin/fetchers", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("Authorization", "Bearer "+token(t, "source-pricing", auth.Create))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	if response.Code != 415 || counter.Count.Load() != 0 {
		t.Fatalf("unsupported media reached storage: %d", response.Code)
	}
}
