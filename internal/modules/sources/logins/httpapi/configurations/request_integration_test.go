//go:build integration

package configurations_test

import (
	"context"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPLoginScopeAndSetBounds(t *testing.T) {
	router, _, counter, _ := fixture(t)
	for _, route := range []struct {
		method, path string
		mask         uint64
	}{
		{"GET", "/admin/providers/0/login", auth.Read},
		{"PUT", "/admin/providers/0/login", auth.Update},
		{"DELETE", "/admin/providers/0/login", auth.Delete},
		{"GET", "/admin/providers/batch/logins?ids=0", auth.Read},
	} {
		for _, credentials := range []struct {
			token  string
			status int
		}{
			{"", 401}, {token(t, "system", 15), 403}, {token(t, "source-pricing", 15&^route.mask), 403},
			{token(t, "source-pricing", route.mask), 400},
		} {
			req := httptest.NewRequest(route.method, route.path, nil)
			if credentials.token != "" {
				req.Header.Set("Authorization", "Bearer "+credentials.token)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if response.Code != credentials.status || counter.Count.Load() != 0 {
				t.Fatalf("%s %s mask: status=%d want=%d queries=%d", route.method, route.path, response.Code, credentials.status, counter.Count.Load())
			}
		}
	}
	for _, query := range []string{"", "?ids=0", "?ids=invalid", "?ids=9223372036854775808", "?ids=1" + strings.Repeat("&ids=1", 100)} {
		got := request(t, router, "GET", "/admin/providers/batch/logins"+query, "", auth.Read)
		if got.Code != 400 || counter.Count.Load() != 0 {
			t.Fatalf("set bounds reached storage: %d", got.Code)
		}
	}
}

func TestHTTPLoginDeadlineAndCancellationPreserveConfiguration(t *testing.T) {
	router, pool, _, id := fixture(t)
	path := "/admin/providers/" + strconv.FormatInt(id, 10) + "/login"
	for _, canceled := range []bool{false, true} {
		ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
		if canceled {
			cancel()
			ctx, cancel = context.WithCancel(t.Context())
			cancel()
		}
		req := httptest.NewRequest("PUT", path, strings.NewReader(configuration())).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer "+token(t, "source-pricing", auth.Update))
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		cancel()
		if !canceled && response.Code != 504 {
			t.Fatalf("deadline: %d %s", response.Code, response.Body.String())
		}
	}
	var count int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM logins").Scan(&count); err != nil || count != 0 {
		t.Fatalf("interrupted request saved configuration: %v", err)
	}
	connection, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Release()
	response := request(t, router, "GET", path, "", auth.Read)
	if response.Code != 504 {
		t.Fatalf("configured timeout failed to cancel pool acquisition: %d", response.Code)
	}
	connection.Release()
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("interrupted request retained a connection")
	}
}

func TestHTTPLoginStorageErrorsAreSanitized(t *testing.T) {
	router, pool, _, id := fixture(t)
	if _, err := pool.Exec(t.Context(), "ALTER TABLE logins RENAME COLUMN inputs TO unavailable_inputs"); err != nil {
		t.Fatal(err)
	}
	response := request(t, router, "GET", "/admin/providers/"+strconv.FormatInt(id, 10)+"/login", "", auth.Read)
	if response.Code != 500 || strings.Contains(response.Body.String(), "unavailable_inputs") || !strings.Contains(response.Body.String(), "Internal server error") {
		t.Fatalf("native error leaked: %d %s", response.Code, response.Body.String())
	}
}
