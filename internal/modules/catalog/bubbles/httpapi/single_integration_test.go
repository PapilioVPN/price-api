//go:build integration

package httpapi_test

import (
	"context"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	bubblehttp "github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/httpapi"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPBubbleLifecycleAndIndependentAssets(t *testing.T) {
	router, pool, counter := fixture(t)
	response := request(t, router, "POST", "/admin/bubbles",
		`{"code":"GOLD","title":"حباب طلا","color":"#abc","icon_url":"/bubble.svg","priority":7}`, auth.Create)
	created := data[bubblehttp.BubbleResponse](t, response, 201)
	if created.ID <= 0 || created.Code != "GOLD" || created.Title != "حباب طلا" || !created.IsActive || created.Priority != 7 ||
		created.Color == nil || *created.Color != "#abc" || created.IconURL == nil || *created.IconURL != "/bubble.svg" ||
		created.CreatedAt.IsZero() || counter.Count.Load() != 1 {
		t.Fatalf("creation lost fields, defaults or performed extra I/O: %+v queries=%d", created, counter.Count.Load())
	}
	path := "/admin/bubbles/" + strconv.FormatInt(created.ID, 10)
	if response.Header().Get("Location") != path {
		t.Fatal("creation did not identify its resource location")
	}
	for _, lookup := range []string{path, "/admin/bubbles/codes/GOLD"} {
		counter.Count.Store(0)
		found := data[bubblehttp.BubbleResponse](t, request(t, router, "GET", lookup, "", auth.Read), 200)
		if found.ID != created.ID || found.Title != created.Title || counter.Count.Load() != 1 {
			t.Fatalf("single read: %+v queries=%d", found, counter.Count.Load())
		}
	}
	counter.Count.Store(0)
	updated := data[bubblehttp.BubbleResponse](t, request(t, router, "PATCH", path,
		`{"is_active":false,"priority":0,"color":null,"icon_url":null}`, auth.Update), 200)
	if updated.IsActive || updated.Priority != 0 || updated.Color != nil || updated.IconURL != nil || updated.Title != created.Title ||
		updated.Code != created.Code || !updated.CreatedAt.Equal(created.CreatedAt) || counter.Count.Load() != 1 {
		t.Fatalf("partial update lost field presence: %+v queries=%d", updated, counter.Count.Load())
	}
	if response := request(t, router, "POST", "/admin/bubbles", `{"code":"GOLD","title":"Duplicate"}`, auth.Create); response.Code != 409 {
		t.Fatalf("duplicate code: %d %s", response.Code, response.Body.String())
	}
	if response := request(t, router, "GET", "/admin/bubbles/codes/gold", "", auth.Read); response.Code != 404 {
		t.Fatalf("codes must match exactly: %d", response.Code)
	}
	// A matching asset may appear later; deleting its bubble must preserve the asset.
	if _, err := pool.Exec(t.Context(), "INSERT INTO assets (title, code) VALUES ($1, $2)", "Independent asset", created.Code); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	deleted := data[bubblehttp.BubbleResponse](t, request(t, router, "DELETE", path, "", auth.Delete), 200)
	if deleted.ID != created.ID || deleted.IsActive || counter.Count.Load() != 1 {
		t.Fatalf("delete lost the removed representation: %+v queries=%d", deleted, counter.Count.Load())
	}
	var title string
	if err := pool.QueryRow(t.Context(), "SELECT title FROM assets WHERE code = $1", created.Code).Scan(&title); err != nil || title != "Independent asset" {
		t.Fatalf("bubble deletion changed asset storage: %q, %v", title, err)
	}
	for _, method := range []string{"GET", "PATCH", "DELETE"} {
		response := request(t, router, method, path, `{"title":"Missing"}`, auth.Read|auth.Update|auth.Delete)
		if response.Code != 404 {
			t.Fatalf("missing %s: %d %s", method, response.Code, response.Body.String())
		}
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("HTTP lifecycle retained a pooled connection")
	}
}

func TestHTTPBubbleRejectsInvalidMutationsBeforeStorage(t *testing.T) {
	router, _, counter := fixture(t)
	for _, test := range []struct {
		method, path, body string
		status             int
	}{
		{"POST", "/admin/bubbles", `{"code":"","title":"Bubble"}`, 400},
		{"POST", "/admin/bubbles", `{"code":"GOLD","title":"Bubble","is_active":null}`, 400},
		{"POST", "/admin/bubbles", `{"code":"GOLD","title":"Bubble","unknown":true}`, 400},
		{"POST", "/admin/bubbles", `{"code":"GOLD","title":"Bubble"} {}`, 400},
		{"POST", "/admin/bubbles", `null`, 400},
		{"POST", "/admin/bubbles", `{"code":"GOLD","title":"` + strings.Repeat("a", 1100) + `"}`, 413},
		{"PATCH", "/admin/bubbles/1", `{}`, 400},
		{"PATCH", "/admin/bubbles/1", `null`, 400},
		{"PATCH", "/admin/bubbles/1", `{"code":"NEW"}`, 400},
		{"PATCH", "/admin/bubbles/1", `{"title":null}`, 400},
		{"PATCH", "/admin/bubbles/1", `{"priority":2147483648}`, 400},
		{"DELETE", "/admin/bubbles/not-an-id", "", 400},
		{"GET", "/admin/bubbles/9223372036854775808", "", 400},
		{"GET", "/admin/bubbles/0", "", 400},
	} {
		t.Run(test.method+test.path+test.body[:min(len(test.body), 30)], func(t *testing.T) {
			response := request(t, router, test.method, test.path, test.body, 15)
			if response.Code != test.status || counter.Count.Load() != 0 {
				t.Fatalf("invalid input reached storage: status=%d queries=%d body=%s", response.Code, counter.Count.Load(), response.Body.String())
			}
		})
	}
	req := httptest.NewRequest("POST", "/admin/bubbles", strings.NewReader(`{"code":"GOLD","title":"Bubble"}`))
	req.Header.Set("Authorization", "Bearer "+token(t, "pricing", auth.Create))
	req.Header.Set("Content-Type", "text/plain")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	if response.Code != 415 || counter.Count.Load() != 0 {
		t.Fatalf("unsupported media reached storage: %d", response.Code)
	}
}

func TestHTTPBubbleCodesDecodeOnce(t *testing.T) {
	router, _, _ := fixture(t)
	for _, code := range []string{"batch", "codes", "GOLD/18", "%2F", "%", "طلای ۱۸"} {
		created := data[bubblehttp.BubbleResponse](t, request(t, router, "POST", "/admin/bubbles",
			`{"code":"`+code+`","title":"Bubble"}`, auth.Create), 201)
		found := data[bubblehttp.BubbleResponse](t, request(t, router, "GET", "/admin/bubbles/codes/"+url.PathEscape(code), "", auth.Read), 200)
		if found.ID != created.ID || found.Code != code {
			t.Fatalf("HTTP decoding changed code identity: %+v", found)
		}
	}
}

func TestHTTPBubbleCancellationAndDeadlineDoNotWrite(t *testing.T) {
	router, pool, _ := fixture(t)
	for _, canceled := range []bool{false, true} {
		ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
		if canceled {
			cancel()
			ctx, cancel = context.WithCancel(t.Context())
			cancel()
		}
		req := httptest.NewRequest("POST", "/admin/bubbles", strings.NewReader(`{"code":"STOPPED","title":"Stopped"}`)).WithContext(ctx)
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
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM bubbles").Scan(&count); err != nil || count != 0 || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("interrupted HTTP mutation persisted or retained a connection: %d, %v", count, err)
	}
}

func TestHTTPBubbleConfiguredTimeoutReleasesPoolWait(t *testing.T) {
	router, pool, _ := fixture(t)
	connection, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Release()
	response := request(t, router, "GET", "/admin/bubbles/1", "", auth.Read)
	if response.Code != 504 || !strings.Contains(response.Body.String(), "Request timed out") {
		t.Fatalf("configured deadline did not cancel acquisition: %d %s", response.Code, response.Body.String())
	}
	connection.Release()
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("timed-out request retained a connection")
	}
}

func TestHTTPBubbleStorageErrorsAreSanitized(t *testing.T) {
	router, pool, _ := fixture(t)
	if _, err := pool.Exec(t.Context(), "DROP TABLE bubbles"); err != nil {
		t.Fatal(err)
	}
	response := request(t, router, "GET", "/admin/bubbles/1", "", auth.Read)
	if response.Code != 500 || strings.Contains(response.Body.String(), "relation") || !strings.Contains(response.Body.String(), "Internal server error") {
		t.Fatalf("native storage error leaked into the response: %d %s", response.Code, response.Body.String())
	}
}
