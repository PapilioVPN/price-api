//go:build integration

package httpapi_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPSymbolRejectsInvalidMutationsBeforeStorage(t *testing.T) {
	router, _, counter, assetID := fixture(t)
	valid := fmt.Sprintf(`{"asset_id":%d,"code":"GOLD","title":"Gold","currency":"rial"}`, assetID)
	for _, test := range []struct {
		method, path, body string
		status             int
	}{
		{"POST", "/admin/symbols", `{"code":"GOLD","title":"Gold","currency":"rial"}`, 400},
		{"POST", "/admin/symbols", fmt.Sprintf(`{"asset_id":%d,"code":"GOLD","title":"Gold"}`, assetID), 400},
		{"POST", "/admin/symbols", strings.Replace(valid, `"rial"`, `"unknown"`, 1), 400},
		{"POST", "/admin/symbols", strings.TrimSuffix(valid, "}") + `,"is_active":null}`, 400},
		{"POST", "/admin/symbols", strings.TrimSuffix(valid, "}") + `,"extra":true}`, 400},
		{"POST", "/admin/symbols", valid + ` {}`, 400},
		{"POST", "/admin/symbols", `null`, 400},
		{"POST", "/admin/symbols", strings.Replace(valid, `"title":"Gold"`, `"title":"`+strings.Repeat("a", 1100)+`"`, 1), 413},
		{"PATCH", "/admin/symbols/1", `{}`, 400},
		{"PATCH", "/admin/symbols/1", `{"code":"NEW"}`, 400},
		{"PATCH", "/admin/symbols/1", `{"asset_id":2}`, 400},
		{"PATCH", "/admin/symbols/1", `{"currency":null}`, 400},
		{"PATCH", "/admin/symbols/1", `{"title":null}`, 400},
		{"PATCH", "/admin/symbols/1", `{"priority":2147483648}`, 400},
		{"DELETE", "/admin/symbols/not-an-id", "", 400},
		{"GET", "/admin/symbols/9223372036854775808", "", 400},
		{"GET", "/admin/symbols/0", "", 400},
	} {
		counter.Count.Store(0)
		response := request(t, router, test.method, test.path, test.body, 15)
		if response.Code != test.status || counter.Count.Load() != 0 {
			t.Fatalf("invalid %s %s reached storage: status=%d body=%s queries=%d", test.method, test.path,
				response.Code, response.Body.String(), counter.Count.Load())
		}
	}
	req := httptest.NewRequest("POST", "/admin/symbols", strings.NewReader(valid))
	req.Header.Set("Authorization", "Bearer "+token(t, "pricing", auth.Create))
	req.Header.Set("Content-Type", "text/plain")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	if response.Code != 415 || counter.Count.Load() != 0 {
		t.Fatalf("unsupported media type reached storage: %d", response.Code)
	}
}

func TestHTTPSymbolCollectionBoundsBeforeStorage(t *testing.T) {
	router, _, counter, _ := fixture(t)
	for _, path := range []string{
		"/admin/symbols/batch", "/admin/symbols/batch?ids=bad", "/admin/symbols/batch?ids=-1",
		"/admin/symbols/codes", "/admin/symbols/codes?codes=",
		"/admin/assets/0/symbols", "/admin/assets/bad/symbols", "/admin/assets/9223372036854775808/symbols",
		"/admin/assets/batch/symbols", "/admin/assets/batch/symbols?ids=bad", "/admin/assets/batch/symbols?ids=-1",
		"/admin/symbols?asset_id=bad", "/admin/symbols?asset_id=0", "/admin/symbols?asset_id=9223372036854775808",
		"/admin/symbols?limit=1", "/admin/symbols?offset=0",
		"/admin/symbols?page=-1", "/admin/symbols?per_page=-1",
		"/admin/symbols?page=9223372036854775807&per_page=100",
		"/admin/symbols?per_page=101", "/admin/symbols?per_page=0", "/admin/symbols?per_page=bad",
		"/admin/symbols?page=0", "/admin/symbols?page=bad", "/admin/symbols?is_active=bad",
		"/admin/symbols/batch?" + strings.Repeat("ids=1&", 101),
		"/admin/symbols/codes?" + strings.Repeat("codes=GOLD&", 101),
		"/admin/assets/batch/symbols?" + strings.Repeat("ids=1&", 101),
	} {
		response := request(t, router, "GET", path, "", auth.Read)
		if response.Code != 400 || counter.Count.Load() != 0 {
			t.Fatalf("invalid collection request reached storage: %s status=%d queries=%d", path, response.Code, counter.Count.Load())
		}
	}
}

func TestHTTPSymbolPermissionsBeforeParsingAndStorage(t *testing.T) {
	router, _, counter, _ := fixture(t)
	for _, test := range []struct {
		method, path string
		wrong        uint64
	}{
		{"GET", "/admin/symbols", auth.Create},
		{"GET", "/admin/symbols/1", auth.Update},
		{"GET", "/admin/symbols/codes/GOLD", auth.Delete},
		{"GET", "/admin/symbols/batch?ids=1", auth.Create},
		{"GET", "/admin/symbols/codes?codes=GOLD", auth.Create},
		{"GET", "/admin/assets/1/symbols", auth.Create},
		{"GET", "/admin/assets/batch/symbols?ids=1", auth.Create},
		{"POST", "/admin/symbols", auth.Read},
		{"PATCH", "/admin/symbols/1", auth.Read},
		{"DELETE", "/admin/symbols/1", auth.Read},
	} {
		for _, authorization := range []string{"", "Bearer " + token(t, "system", 15), "Bearer " + token(t, "pricing", test.wrong)} {
			req := httptest.NewRequest(test.method, test.path, strings.NewReader("invalid body"))
			req.Header.Set("Authorization", authorization)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			want := 403
			if authorization == "" {
				want = 401
			}
			if response.Code != want || counter.Count.Load() != 0 {
				t.Fatalf("permission check did not precede parsing/storage: %s %s status=%d queries=%d", test.method, test.path, response.Code, counter.Count.Load())
			}
		}
	}
}

func TestHTTPSymbolDeadlineAndCancellationDoNotPersist(t *testing.T) {
	router, pool, _, assetID := fixture(t)
	for _, canceled := range []bool{false, true} {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		if canceled {
			cancel()
			ctx, cancel = context.WithCancel(context.Background())
			cancel()
		}
		req := httptest.NewRequest("POST", "/admin/symbols", strings.NewReader(
			fmt.Sprintf(`{"asset_id":%d,"code":"STOPPED","title":"Stopped","currency":"rial"}`, assetID))).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token(t, "pricing", auth.Create))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		cancel()
		if !canceled && response.Code != 504 {
			t.Fatalf("deadline status: %d %s", response.Code, response.Body.String())
		}
	}
	var count int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM symbols").Scan(&count); err != nil || count != 0 || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("interrupted request persisted or retained a connection: %d, %v", count, err)
	}
}

func TestHTTPSymbolConfiguredDeadlineReleasesPoolWait(t *testing.T) {
	router, pool, _, assetID := fixture(t)
	connection, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Release()
	for _, path := range []string{"/admin/symbols/1", fmt.Sprintf("/admin/assets/%d/symbols", assetID), "/admin/assets/batch/symbols?ids=1"} {
		response := request(t, router, "GET", path, "", auth.Read)
		if response.Code != 504 || !strings.Contains(response.Body.String(), "Request timed out") {
			t.Fatalf("configured deadline did not cancel %s: %d %s", path, response.Code, response.Body.String())
		}
	}
	connection.Release()
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("timed-out request retained a connection")
	}
}

func TestHTTPSymbolStorageErrorsAreSanitized(t *testing.T) {
	router, pool, _, _ := fixture(t)
	if _, err := pool.Exec(t.Context(), "ALTER TABLE symbols RENAME TO unavailable_symbols"); err != nil {
		t.Fatal(err)
	}
	response := request(t, router, "GET", "/admin/symbols/1", "", auth.Read)
	if response.Code != 500 || strings.Contains(response.Body.String(), "relation") || !strings.Contains(response.Body.String(), "Internal server error") {
		t.Fatalf("storage failure leaked into the response: %d %s", response.Code, response.Body.String())
	}
}
