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

	grouphttp "github.com/PapilioVPN/price-api/internal/modules/sources/groups/httpapi"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPGroupRejectsInvalidMutationsBeforeStorage(t *testing.T) {
	router, _, counter := fixture(t)
	for _, test := range []struct {
		method, path, body string
		status             int
	}{
		{"POST", "/admin/source-groups", `{"code":"","title":"Group"}`, 400},
		{"POST", "/admin/source-groups", `{"code":"GOLD","title":"Group","is_active":null}`, 400},
		{"POST", "/admin/source-groups", `{"code":"GOLD","title":"Group","unknown":true}`, 400},
		{"POST", "/admin/source-groups", `{"code":"GOLD","title":"Group"} {}`, 400},
		{"POST", "/admin/source-groups", `null`, 400},
		{"POST", "/admin/source-groups", `{"code":"GOLD","title":"` + strings.Repeat("a", 1100) + `"}`, 413},
		{"PATCH", "/admin/source-groups/1", `{}`, 400},
		{"PATCH", "/admin/source-groups/1", `null`, 400},
		{"PATCH", "/admin/source-groups/1", `{"code":"NEW"}`, 400},
		{"PATCH", "/admin/source-groups/1", `{"title":null}`, 400},
		{"PATCH", "/admin/source-groups/1", `{"is_active":null}`, 400},
		{"DELETE", "/admin/source-groups/not-an-id", "", 400},
		{"GET", "/admin/source-groups/9223372036854775808", "", 400},
		{"GET", "/admin/source-groups/0", "", 400},
	} {
		t.Run(test.method+test.path+test.body[:min(len(test.body), 30)], func(t *testing.T) {
			response := request(t, router, test.method, test.path, test.body, 15)
			if response.Code != test.status || counter.Count.Load() != 0 {
				t.Fatalf("invalid input reached storage: status=%d queries=%d body=%s", response.Code, counter.Count.Load(), response.Body.String())
			}
		})
	}
	req := httptest.NewRequest("POST", "/admin/source-groups", strings.NewReader(`{"code":"GOLD","title":"Group"}`))
	req.Header.Set("Authorization", "Bearer "+token(t, "source-pricing", auth.Create))
	req.Header.Set("Content-Type", "text/plain")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	if response.Code != 415 || counter.Count.Load() != 0 {
		t.Fatalf("unsupported media reached storage: %d", response.Code)
	}
}

func TestHTTPGroupCodesDecodeOnce(t *testing.T) {
	router, _, _ := fixture(t)
	for _, code := range []string{"batch", "codes", "GOLD/18", "%2F", "%", "طلای ۱۸"} {
		created := data[grouphttp.GroupResponse](t, request(t, router, "POST", "/admin/source-groups",
			`{"code":"`+code+`","title":"Group"}`, auth.Create), 201)
		found := data[grouphttp.GroupResponse](t, request(t, router, "GET", "/admin/source-groups/codes/"+url.PathEscape(code), "", auth.Read), 200)
		if found.ID != created.ID || found.Code != code {
			t.Fatalf("HTTP decoding changed code identity: %+v", found)
		}
	}
}

func TestHTTPGroupCancellationAndDeadlineDoNotWrite(t *testing.T) {
	router, pool, _ := fixture(t)
	for _, canceled := range []bool{false, true} {
		ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
		if canceled {
			cancel()
			ctx, cancel = context.WithCancel(t.Context())
			cancel()
		}
		req := httptest.NewRequest("POST", "/admin/source-groups", strings.NewReader(`{"code":"STOPPED","title":"Stopped"}`)).WithContext(ctx)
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
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM source_groups").Scan(&count); err != nil || count != 0 || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("interrupted HTTP mutation persisted or retained a connection: %d, %v", count, err)
	}
}

func TestHTTPGroupConfiguredTimeoutReleasesPoolWait(t *testing.T) {
	router, pool, _ := fixture(t)
	connection, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Release()
	response := request(t, router, "GET", "/admin/source-groups/1", "", auth.Read)
	if response.Code != 504 || !strings.Contains(response.Body.String(), "Request timed out") {
		t.Fatalf("configured deadline did not cancel acquisition: %d %s", response.Code, response.Body.String())
	}
	connection.Release()
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("timed-out request retained a connection")
	}
}

func TestHTTPGroupStorageErrorsAreSanitized(t *testing.T) {
	router, pool, _ := fixture(t)
	if _, err := pool.Exec(t.Context(), "ALTER TABLE source_groups RENAME COLUMN title TO unavailable_title"); err != nil {
		t.Fatal(err)
	}
	response := request(t, router, "GET", "/admin/source-groups/1", "", auth.Read)
	if response.Code != 500 || strings.Contains(response.Body.String(), "relation") || !strings.Contains(response.Body.String(), "Internal server error") {
		t.Fatalf("native storage error leaked into the response: %d %s", response.Code, response.Body.String())
	}
}

func TestHTTPGroupLifecycle(t *testing.T) {
	router, pool, counter := fixture(t)
	response := request(t, router, "POST", "/admin/source-groups", `{"code":"SUPPLIER","title":"تأمین‌کننده"}`, auth.Create)
	created := data[grouphttp.GroupResponse](t, response, 201)
	if created.ID <= 0 || created.Code != "SUPPLIER" || created.Title != "تأمین‌کننده" || !created.IsActive ||
		created.CreatedAt.IsZero() || counter.Count.Load() != 1 {
		t.Fatalf("creation lost defaults or performed extra I/O: %+v queries=%d", created, counter.Count.Load())
	}
	path := "/admin/source-groups/" + strconv.FormatInt(created.ID, 10)
	if response.Header().Get("Location") != path {
		t.Fatal("creation did not identify its resource location")
	}
	for _, lookup := range []string{path, "/admin/source-groups/codes/SUPPLIER"} {
		counter.Count.Store(0)
		found := data[grouphttp.GroupResponse](t, request(t, router, "GET", lookup, "", auth.Read), 200)
		if found.ID != created.ID || found.Title != created.Title || counter.Count.Load() != 1 {
			t.Fatalf("single read: %+v queries=%d", found, counter.Count.Load())
		}
	}
	counter.Count.Store(0)
	updated := data[grouphttp.GroupResponse](t, request(t, router, "PATCH", path, `{"is_active":false}`, auth.Update), 200)
	if updated.IsActive || updated.Title != created.Title || updated.Code != created.Code ||
		!updated.CreatedAt.Equal(created.CreatedAt) || !updated.UpdatedAt.After(created.UpdatedAt) || counter.Count.Load() != 1 {
		t.Fatalf("partial update lost presence or identity: %+v queries=%d", updated, counter.Count.Load())
	}
	updated = data[grouphttp.GroupResponse](t, request(t, router, "PATCH", path, `{"title":"Updated"}`, auth.Update), 200)
	if updated.Title != "Updated" || updated.IsActive {
		t.Fatalf("omitted activity changed: %+v", updated)
	}
	for _, test := range []struct {
		method, path, body string
		status             int
	}{
		{"POST", "/admin/source-groups", `{"code":"SUPPLIER","title":"Duplicate"}`, 409},
		{"GET", "/admin/source-groups/codes/supplier", "", 404},
	} {
		if got := request(t, router, test.method, test.path, test.body, 15); got.Code != test.status {
			t.Fatalf("%s %s: %d %s", test.method, test.path, got.Code, got.Body.String())
		}
	}
	inactive := data[grouphttp.GroupResponse](t, request(t, router, "POST", "/admin/source-groups",
		`{"code":"supplier","title":"Another","is_active":false}`, auth.Create), 201)
	if inactive.IsActive || inactive.ID == created.ID {
		t.Fatalf("explicit false or case-sensitive code lost: %+v", inactive)
	}
	counter.Count.Store(0)
	deleted := data[grouphttp.GroupResponse](t, request(t, router, "DELETE", path, "", auth.Delete), 200)
	if deleted.ID != created.ID || deleted.Title != "Updated" || deleted.IsActive || counter.Count.Load() != 2 {
		t.Fatalf("delete did not return the removed group: %+v queries=%d", deleted, counter.Count.Load())
	}
	for _, method := range []string{"GET", "PATCH", "DELETE"} {
		got := request(t, router, method, path, `{"title":"Missing"}`, 15)
		if got.Code != 404 {
			t.Fatalf("missing %s: %d %s", method, got.Code, got.Body.String())
		}
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("HTTP lifecycle retained a pooled connection")
	}
}

func TestHTTPGroupDeletionChecksUsageBeforeDeleting(t *testing.T) {
	for _, active := range []bool{false, true} {
		t.Run(strconv.FormatBool(active), func(t *testing.T) {
			router, pool, counter := fixture(t)
			group := data[grouphttp.GroupResponse](t, request(t, router, "POST", "/admin/source-groups",
				`{"code":"USED","title":"Used group"}`, auth.Create), 201)
			if _, err := pool.Exec(t.Context(), "INSERT INTO providers (group_id, title, code, is_active) VALUES ($1, $2, $3, $4)",
				group.ID, "Provider", "P", active); err != nil {
				t.Fatal(err)
			}
			path := "/admin/source-groups/" + strconv.FormatInt(group.ID, 10)
			counter.Count.Store(0)
			response := request(t, router, "DELETE", path, "", auth.Delete)
			if response.Code != 409 || counter.Count.Load() != 1 || !strings.Contains(response.Body.String(), "Group is used by providers") {
				t.Fatalf("usage must reject deletion after one EXISTS read: %d %s queries=%d", response.Code, response.Body.String(), counter.Count.Load())
			}
			var count int
			if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM providers WHERE group_id = $1", group.ID).Scan(&count); err != nil || count != 1 {
				t.Fatalf("rejected deletion changed provider data: count=%d error=%v", count, err)
			}
			found := data[grouphttp.GroupResponse](t, request(t, router, "GET", path, "", auth.Read), 200)
			if found.ID != group.ID {
				t.Fatal("rejected deletion removed the group")
			}
			if _, err := pool.Exec(t.Context(), "DELETE FROM providers WHERE group_id = $1", group.ID); err != nil {
				t.Fatal(err)
			}
			counter.Count.Store(0)
			removed := data[grouphttp.GroupResponse](t, request(t, router, "DELETE", path, "", auth.Delete), 200)
			if removed.ID != group.ID || counter.Count.Load() != 2 || pool.Stat().AcquiredConns() != 0 {
				t.Fatalf("unused group deletion: %+v queries=%d", removed, counter.Count.Load())
			}
		})
	}
}

func TestHTTPGroupDeletionStopsWhenUsageReadFails(t *testing.T) {
	router, pool, counter := fixture(t)
	group := data[grouphttp.GroupResponse](t, request(t, router, "POST", "/admin/source-groups",
		`{"code":"KEEP","title":"Keep group"}`, auth.Create), 201)
	if _, err := pool.Exec(t.Context(), "ALTER TABLE providers RENAME COLUMN group_id TO unavailable_group_id"); err != nil {
		t.Fatal(err)
	}
	path := "/admin/source-groups/" + strconv.FormatInt(group.ID, 10)
	counter.Count.Store(0)
	response := request(t, router, "DELETE", path, "", auth.Delete)
	if response.Code != 500 || counter.Count.Load() != 1 || strings.Contains(response.Body.String(), "relation") {
		t.Fatalf("failed usage read must stop deletion and hide storage details: %d %s queries=%d", response.Code, response.Body.String(), counter.Count.Load())
	}
	found := data[grouphttp.GroupResponse](t, request(t, router, "GET", path, "", auth.Read), 200)
	if found.ID != group.ID || pool.Stat().AcquiredConns() != 0 {
		t.Fatal("failed usage read removed the group or retained a connection")
	}
}
