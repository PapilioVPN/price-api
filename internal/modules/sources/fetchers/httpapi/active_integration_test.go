//go:build integration

package httpapi_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/app/services"
	fetcherhttp "github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/httpapi"
	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPFetcherActiveReadsCompleteSet(t *testing.T) {
	router, pool, counter, providerID := fixture(t)
	for _, credentials := range []struct {
		token  string
		status int
	}{
		{"", 401}, {token(t, "system", 15), 403}, {token(t, "source-pricing", auth.Update), 403},
	} {
		req := httptest.NewRequest("GET", "/admin/fetchers/active", nil)
		if credentials.token != "" {
			req.Header.Set("Authorization", "Bearer "+credentials.token)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		if response.Code != credentials.status || counter.Count.Load() != 0 {
			t.Fatalf("unauthorized active read reached SQL: %d", response.Code)
		}
	}
	items := data[[]fetcherhttp.FetcherResponse](t, request(t, router, "GET", "/admin/fetchers/active", "", auth.Read), 200)
	if items == nil || len(items) != 0 || counter.Count.Load() != 1 {
		t.Fatalf("empty active set: %+v queries=%d", items, counter.Count.Load())
	}
	// Fetcher activity is explicit; it does not silently encode provider execution policy.
	if _, err := pool.Exec(t.Context(), "UPDATE providers SET is_active=false WHERE id=$1", providerID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO fetchers (provider_id, title, code, is_active, request, poll_interval_ns)
		SELECT $1, 'Request ' || n, 'F_' || n, n<=123,
		'{"Method":"GET","URL":"https://example.invalid/quotes","Timeout":750000001}', 5000000001
		FROM generate_series(1,140) AS n`, providerID); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	response := request(t, router, "GET", "/admin/fetchers/active", "", auth.Read)
	items = data[[]fetcherhttp.FetcherResponse](t, response, 200)
	if len(items) != 123 || counter.Count.Load() != 1 || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("active set was truncated or used extra queries: count=%d queries=%d", len(items), counter.Count.Load())
	}
	for i, item := range items {
		if !item.IsActive || item.ProviderID != providerID || item.Request.Timeout != "750.000001ms" || item.PollInterval != "5.000000001s" || i > 0 && item.ID <= items[i-1].ID {
			t.Fatalf("incomplete/unordered/inactive definition: %+v", item)
		}
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (services.Collection{Repository: postgres.Repository{DB: pool}}).GetActive(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("active service lost cancellation: %v", err)
	}
	if _, err := pool.Exec(t.Context(), "ALTER TABLE fetchers RENAME COLUMN title TO unavailable_title"); err != nil {
		t.Fatal(err)
	}
	if got := request(t, router, "GET", "/admin/fetchers/active", "", auth.Read); got.Code != 500 {
		t.Fatalf("active storage failure: %d %s", got.Code, got.Body.String())
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("active read retained a connection")
	}
}
