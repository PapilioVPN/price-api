//go:build integration

package definitions_test

import (
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"

	grouphttp "github.com/PapilioVPN/price-api/internal/modules/sources/groups/httpapi"
	providerdefinitions "github.com/PapilioVPN/price-api/internal/modules/sources/providers/httpapi/definitions"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPProviderLifecycleAndGroupTransfer(t *testing.T) {
	router, pool, counter, groupID := fixture(t)
	body := fmt.Sprintf(`{"group_id":%d,"code":"UNION","title":"اتحادیه","website_url":"https://example.test","icon_url":"/icons/union.svg","color":"#ABCDEF"}`, groupID)
	response := request(t, router, "POST", "/admin/providers", body, auth.Create)
	created := data[providerdefinitions.ProviderResponse](t, response, 201)
	path := "/admin/providers/" + strconv.FormatInt(created.ID, 10)
	if response.Header().Get("Location") != path || created.ID <= 0 || created.GroupID != groupID || created.Code != "UNION" ||
		created.Title != "اتحادیه" || !created.IsActive || created.WebsiteURL == nil || *created.WebsiteURL != "https://example.test" ||
		created.IconURL == nil || *created.IconURL != "/icons/union.svg" || created.Color == nil || *created.Color != "#ABCDEF" ||
		created.CreatedAt.IsZero() || counter.Count.Load() != 1 {
		t.Fatalf("creation lost fields/defaults or performed extra I/O: %+v queries=%d", created, counter.Count.Load())
	}
	for _, lookup := range []string{path, "/admin/providers/codes/UNION"} {
		counter.Count.Store(0)
		got := data[providerdefinitions.ProviderResponse](t, request(t, router, "GET", lookup, "", auth.Read), 200)
		if !reflect.DeepEqual(got, created) || counter.Count.Load() != 1 {
			t.Fatalf("single read: %+v queries=%d", got, counter.Count.Load())
		}
	}
	counter.Count.Store(0)
	updated := data[providerdefinitions.ProviderResponse](t, request(t, router, "PATCH", path, `{"title":"Updated"}`, auth.Update), 200)
	if updated.Title != "Updated" || updated.GroupID != groupID || updated.Code != created.Code || !updated.IsActive ||
		updated.WebsiteURL == nil || *updated.WebsiteURL != *created.WebsiteURL || updated.IconURL == nil || *updated.IconURL != *created.IconURL ||
		updated.Color == nil || *updated.Color != *created.Color || !updated.CreatedAt.Equal(created.CreatedAt) ||
		!updated.UpdatedAt.After(created.UpdatedAt) || counter.Count.Load() != 1 {
		t.Fatalf("PATCH changed omitted fields or identity: %+v queries=%d", updated, counter.Count.Load())
	}
	updated = data[providerdefinitions.ProviderResponse](t, request(t, router, "PATCH", path,
		`{"is_active":false,"website_url":null,"icon_url":null,"color":null}`, auth.Update), 200)
	if updated.IsActive || updated.WebsiteURL != nil || updated.IconURL != nil || updated.Color != nil {
		t.Fatalf("false/null values lost: %+v", updated)
	}
	other := data[grouphttp.GroupResponse](t, request(t, router, "POST", "/admin/source-groups", `{"code":"WORLD","title":"World"}`, auth.Create), 201)
	oldPath := fmt.Sprintf("/admin/source-groups/%d", groupID)
	if response := request(t, router, "DELETE", oldPath, "", auth.Delete); response.Code != 409 {
		t.Fatalf("inactive provider must block group deletion: %d %s", response.Code, response.Body.String())
	}
	counter.Count.Store(0)
	updated = data[providerdefinitions.ProviderResponse](t, request(t, router, "PATCH", path, fmt.Sprintf(`{"group_id":%d}`, other.ID), auth.Update), 200)
	if updated.GroupID != other.ID || updated.Title != "Updated" || updated.IsActive || updated.Code != created.Code || counter.Count.Load() != 1 {
		t.Fatalf("group transfer lost presence or added a preread: %+v queries=%d", updated, counter.Count.Load())
	}
	data[grouphttp.GroupResponse](t, request(t, router, "DELETE", oldPath, "", auth.Delete), 200)
	for _, test := range []struct {
		method, path, body string
		status             int
	}{
		{"POST", "/admin/providers", fmt.Sprintf(`{"group_id":%d,"code":"UNION","title":"Duplicate"}`, other.ID), 409},
		{"POST", "/admin/providers", `{"group_id":999999,"code":"MISSING","title":"Missing group"}`, 404},
		{"PATCH", path, `{"group_id":999999}`, 404},
		{"GET", "/admin/providers/codes/union", "", 404},
	} {
		if got := request(t, router, test.method, test.path, test.body, 15); got.Code != test.status {
			t.Fatalf("%s %s: %d %s", test.method, test.path, got.Code, got.Body.String())
		}
	}
	got := data[providerdefinitions.ProviderResponse](t, request(t, router, "GET", path, "", auth.Read), 200)
	if !reflect.DeepEqual(got, updated) {
		t.Fatalf("failed transfer changed provider: %+v", got)
	}
	createdFalse := data[providerdefinitions.ProviderResponse](t, request(t, router, "POST", "/admin/providers",
		fmt.Sprintf(`{"group_id":%d,"code":"union","title":"Other","is_active":false}`, other.ID), auth.Create), 201)
	if createdFalse.IsActive || createdFalse.ID == created.ID {
		t.Fatalf("explicit false/case identity lost: %+v", createdFalse)
	}
	counter.Count.Store(0)
	deleted := data[providerdefinitions.ProviderResponse](t, request(t, router, "DELETE", path, "", auth.Delete), 200)
	if !reflect.DeepEqual(deleted, updated) || counter.Count.Load() != 1 {
		t.Fatalf("delete: %+v queries=%d", deleted, counter.Count.Load())
	}
	for _, method := range []string{"GET", "PATCH", "DELETE"} {
		if got := request(t, router, method, path, `{"title":"Missing"}`, 15); got.Code != 404 {
			t.Fatalf("missing %s: %d %s", method, got.Code, got.Body.String())
		}
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("HTTP lifecycle retained a pooled connection")
	}
}

func TestHTTPProviderCodesDecodeOnce(t *testing.T) {
	router, _, _, groupID := fixture(t)
	for _, code := range []string{"batch", "codes", "GOLD/18", "%2F", "%", "طلای ۱۸"} {
		created := data[providerdefinitions.ProviderResponse](t, request(t, router, "POST", "/admin/providers",
			fmt.Sprintf(`{"group_id":%d,"code":%q,"title":"Provider"}`, groupID, code), auth.Create), 201)
		got := data[providerdefinitions.ProviderResponse](t, request(t, router, "GET", "/admin/providers/codes/"+url.PathEscape(code), "", auth.Read), 200)
		if got.ID != created.ID || got.Code != code {
			t.Fatalf("code identity changed: %+v", got)
		}
	}
}

func TestHTTPProviderRejectsInvalidInputBeforeStorage(t *testing.T) {
	router, _, counter, _ := fixture(t)
	for _, test := range []struct {
		method, path, body string
		status             int
	}{
		{"POST", "/admin/providers", `{}`, 400},
		{"POST", "/admin/providers", `null`, 400},
		{"POST", "/admin/providers", `{"group_id":null,"code":"P","title":"Provider"}`, 400},
		{"POST", "/admin/providers", `{"group_id":1,"code":"P","title":"Provider","is_active":null}`, 400},
		{"POST", "/admin/providers", `{"group_id":1,"code":"P","title":"Provider","website_url":"file:///private"}`, 400},
		{"POST", "/admin/providers", `{"group_id":1,"code":"P","title":"Provider","color":"gold"}`, 400},
		{"POST", "/admin/providers", `{"group_id":1,"code":"P","title":"Provider","unknown":true}`, 400},
		{"POST", "/admin/providers", `{} {}`, 400},
		{"POST", "/admin/providers", `{"title":"` + strings.Repeat("a", 1100) + `"}`, 413},
		{"PATCH", "/admin/providers/1", `{}`, 400},
		{"PATCH", "/admin/providers/1", `null`, 400},
		{"PATCH", "/admin/providers/1", `{"code":"CHANGED"}`, 400},
		{"PATCH", "/admin/providers/1", `{"group_id":null}`, 400},
		{"PATCH", "/admin/providers/1", `{"title":null}`, 400},
		{"PATCH", "/admin/providers/1", `{"is_active":null}`, 400},
		{"GET", "/admin/providers/9223372036854775808", "", 400},
		{"DELETE", "/admin/providers/not-an-id", "", 400},
	} {
		if got := request(t, router, test.method, test.path, test.body, 15); got.Code != test.status || counter.Count.Load() != 0 {
			t.Fatalf("invalid request reached storage: %s %s status=%d queries=%d body=%s", test.method, test.path, got.Code, counter.Count.Load(), got.Body.String())
		}
	}
}
