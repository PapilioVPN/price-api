//go:build integration

package httpapi_test

import (
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"

	fetcherhttp "github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/httpapi"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func createBody(providerID int64, code string) string {
	return fmt.Sprintf(`{"provider_id":%d,"code":%q,"title":"قیمت اتحادیه","poll_interval":"5.000000001s","request":{"method":"POST","url":"https://example.invalid/{{path .Credentials.user}}","headers":{"Authorization":["Bearer {{.Credentials.token}}"],"X-Tag":["one","two"],"Cookie":["session={{.Credentials.session}}"]},"query":{"tag":["a","b"]},"body":"{\"token\":{{json .Credentials.token}}}","timeout":"750.000001ms"}}`, providerID, code)
}

func TestHTTPFetcherLifecycleAndRequestReplacement(t *testing.T) {
	router, pool, counter, providerID := fixture(t)
	body := createBody(providerID, "UNION_QUOTES")
	response := request(t, router, "POST", "/admin/fetchers", body, auth.Create)
	created := data[fetcherhttp.FetcherResponse](t, response, 201)
	path := "/admin/fetchers/" + strconv.FormatInt(created.ID, 10)
	if response.Header().Get("Location") != path || response.Header().Get("Cache-Control") != "no-store" ||
		created.ProviderID != providerID || !created.IsActive || created.CreatedAt.IsZero() ||
		created.PollInterval != "5.000000001s" || created.Request.Timeout != "750.000001ms" ||
		created.Request.Body == nil || *created.Request.Body != `{"token":{{json .Credentials.token}}}` ||
		!reflect.DeepEqual(created.Request.Headers["X-Tag"], []string{"one", "two"}) ||
		!reflect.DeepEqual(created.Request.Query["tag"], []string{"a", "b"}) || counter.Count.Load() != 1 {
		t.Fatalf("creation lost request data/defaults or added queries: %+v queries=%d", created, counter.Count.Load())
	}
	for _, lookup := range []string{path, "/admin/fetchers/codes/UNION_QUOTES"} {
		counter.Count.Store(0)
		got := data[fetcherhttp.FetcherResponse](t, request(t, router, "GET", lookup, "", auth.Read), 200)
		if !reflect.DeepEqual(got, created) || counter.Count.Load() != 1 {
			t.Fatalf("single read: %+v queries=%d", got, counter.Count.Load())
		}
	}
	counter.Count.Store(0)
	updated := data[fetcherhttp.FetcherResponse](t, request(t, router, "PATCH", path, `{"title":"Changed","is_active":false}`, auth.Update), 200)
	if updated.Title != "Changed" || updated.IsActive || !reflect.DeepEqual(updated.Request, created.Request) ||
		updated.PollInterval != created.PollInterval || !updated.CreatedAt.Equal(created.CreatedAt) || counter.Count.Load() != 1 {
		t.Fatalf("partial update lost omitted fields: %+v queries=%d", updated, counter.Count.Load())
	}
	counter.Count.Store(0)
	updated = data[fetcherhttp.FetcherResponse](t, request(t, router, "PATCH", path,
		`{"poll_interval":"2s","request":{"method":"GET","url":"https://example.invalid/new","timeout":"1s"}}`, auth.Update), 200)
	if updated.PollInterval != "2s" || updated.Request.Timeout != "1s" || updated.Request.Method != "GET" ||
		updated.Request.URL != "https://example.invalid/new" || updated.Request.Body != nil ||
		len(updated.Request.Headers) != 0 || len(updated.Request.Query) != 0 || updated.IsActive || counter.Count.Load() != 1 {
		t.Fatalf("request was merged instead of replaced: %+v queries=%d", updated, counter.Count.Load())
	}
	for _, test := range []struct {
		method, path, body string
		status             int
	}{
		{"POST", "/admin/fetchers", body, 409},
		{"POST", "/admin/fetchers", createBody(999999, "MISSING"), 404},
		{"GET", "/admin/fetchers/codes/union_quotes", "", 404},
	} {
		if got := request(t, router, test.method, test.path, test.body, 15); got.Code != test.status {
			t.Fatalf("%s %s: %d %s", test.method, test.path, got.Code, got.Body.String())
		}
	}
	falseBody := strings.TrimSuffix(createBody(providerID, "union_quotes"), "}") + `,"is_active":false}`
	other := data[fetcherhttp.FetcherResponse](t, request(t, router, "POST", "/admin/fetchers", falseBody, auth.Create), 201)
	if other.IsActive || other.ID == created.ID {
		t.Fatalf("false/case identity lost: %+v", other)
	}
	counter.Count.Store(0)
	deleted := data[fetcherhttp.FetcherResponse](t, request(t, router, "DELETE", path, "", auth.Delete), 200)
	if !reflect.DeepEqual(deleted, updated) || counter.Count.Load() != 1 {
		t.Fatalf("delete: %+v queries=%d", deleted, counter.Count.Load())
	}
	for _, method := range []string{"GET", "PATCH", "DELETE"} {
		if got := request(t, router, method, path, `{"title":"Missing"}`, 15); got.Code != 404 {
			t.Fatalf("missing %s: %d %s", method, got.Code, got.Body.String())
		}
	}
	var credentials string
	var active bool
	if err := pool.QueryRow(t.Context(), `SELECT p.credentials->>'token', l.is_active FROM providers p JOIN logins l ON l.provider_id=p.id WHERE p.id=$1`, providerID).Scan(&credentials, &active); err != nil || credentials != "old-token" || active {
		t.Fatalf("fetcher mutations changed authentication: %q %t %v", credentials, active, err)
	}
	data[map[string]any](t, request(t, router, "DELETE", fmt.Sprintf("/admin/providers/%d", providerID), "", auth.Delete), 200)
	if got := request(t, router, "GET", fmt.Sprintf("/admin/fetchers/%d", other.ID), "", auth.Read); got.Code != 404 {
		t.Fatalf("provider deletion left fetcher: %d %s", got.Code, got.Body.String())
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("HTTP lifecycle retained a pooled connection")
	}
}

func TestHTTPFetcherCodesDecodeOnce(t *testing.T) {
	router, _, _, providerID := fixture(t)
	for _, code := range []string{"batch", "codes", "GOLD/18", "%2F", "%", "طلای ۱۸"} {
		created := data[fetcherhttp.FetcherResponse](t, request(t, router, "POST", "/admin/fetchers", createBody(providerID, code), auth.Create), 201)
		got := data[fetcherhttp.FetcherResponse](t, request(t, router, "GET", "/admin/fetchers/codes/"+url.PathEscape(code), "", auth.Read), 200)
		if got.ID != created.ID || got.Code != code {
			t.Fatalf("code identity changed: %+v", got)
		}
	}
}

func TestHTTPFetcherRejectsInvalidInputBeforeStorage(t *testing.T) {
	router, _, counter, providerID := fixture(t)
	valid := createBody(providerID, "F")
	invalidCreate := []string{`{}`, `null`, `{} {}`,
		strings.TrimSuffix(valid, "}") + `,"unknown":true}`,
		strings.TrimSuffix(valid, "}") + `,"is_active":null}`,
		strings.Replace(valid, `"poll_interval":"5.000000001s"`, `"poll_interval":null`, 1),
		strings.Replace(valid, `"poll_interval":"5.000000001s"`, `"poll_interval":5000000000`, 1),
		strings.Replace(valid, `"poll_interval":"5.000000001s"`, `"poll_interval":"0s"`, 1),
		strings.Replace(valid, `"timeout":"750.000001ms"`, `"timeout":"bad"`, 1),
		strings.Replace(valid, `"timeout":"750.000001ms"`, `"timeout":750000000`, 1),
		strings.Replace(valid, `"timeout":"750.000001ms"`, `"timeout":null`, 1),
		strings.Replace(valid, `"method":"POST"`, `"method":"INVALID METHOD"`, 1),
	}
	for _, body := range invalidCreate {
		if got := request(t, router, "POST", "/admin/fetchers", body, auth.Create); got.Code != 400 || counter.Count.Load() != 0 {
			t.Fatalf("invalid creation reached storage: %d queries=%d body=%s", got.Code, counter.Count.Load(), got.Body.String())
		}
	}
	for _, body := range []string{`{}`, `null`, `{"code":"NEW"}`, `{"provider_id":1}`, `{"title":null}`, `{"is_active":null}`,
		`{"request":null}`, `{"request":{}}`, `{"request":{"method":"GET","url":"https://example.invalid","timeout":"1s","unknown":true}}`,
		`{"poll_interval":null}`, `{"poll_interval":"bad"}`, `{"poll_interval":"-1s"}`} {
		if got := request(t, router, "PATCH", "/admin/fetchers/1", body, auth.Update); got.Code != 400 || counter.Count.Load() != 0 {
			t.Fatalf("invalid patch reached storage: %d queries=%d body=%s", got.Code, counter.Count.Load(), got.Body.String())
		}
	}
	if got := request(t, router, "POST", "/admin/fetchers", `{"title":"`+strings.Repeat("a", 1100)+`"}`, auth.Create); got.Code != 413 || counter.Count.Load() != 0 {
		t.Fatalf("body limit not enforced before storage: %d", got.Code)
	}
}
