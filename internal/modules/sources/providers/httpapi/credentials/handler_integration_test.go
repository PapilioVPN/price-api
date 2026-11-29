//go:build integration

package credentials_test

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	providercredentials "github.com/PapilioVPN/price-api/internal/modules/sources/providers/httpapi/credentials"
	providerdefinitions "github.com/PapilioVPN/price-api/internal/modules/sources/providers/httpapi/definitions"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPCredentialsReplacementClearingAndProfileIsolation(t *testing.T) {
	router, pool, counter, groupID := fixture(t)
	profile := data[providerdefinitions.ProviderResponse](t, request(t, router, "POST", "/admin/providers", fmt.Sprintf(`{"group_id":%d,"code":"CREDS","title":"Credentials"}`, groupID), auth.Create), 201)
	path := "/admin/providers/" + strconv.FormatInt(profile.ID, 10)
	for _, operation := range []struct {
		method, body string
		want         map[string]string
	}{
		{"GET", "", nil},
		{"PUT", `{"values":{"token":"first","username":"کاربر"}}`, map[string]string{"token": "first", "username": "کاربر"}},
		{"PUT", `{"values":{"token":"replacement"}}`, map[string]string{"token": "replacement"}},
		{"PUT", `{"values":{}}`, map[string]string{}},
		{"PUT", `{"values":null}`, nil},
		{"DELETE", "", nil},
	} {
		counter.Count.Store(0)
		got := data[providercredentials.Response](t, request(t, router, operation.method, path+"/credentials", operation.body, 15), 200)
		if got.ProviderID != profile.ID || (got.Values == nil) != (operation.want == nil) || len(got.Values) != len(operation.want) || counter.Count.Load() != 1 {
			t.Fatal("credential state was lost or operation performed extra queries")
		}
		for name, value := range operation.want {
			if got.Values[name] != value {
				t.Fatal("credential replacement changed a value")
			}
		}
		profileRead := request(t, router, "GET", path, "", auth.Read)
		if strings.Contains(profileRead.Body.String(), "credentials") || strings.Contains(profileRead.Body.String(), "replacement") {
			t.Fatal("provider profile exposed credentials")
		}
		if got := data[providerdefinitions.ProviderResponse](t, profileRead, 200); got.Code != profile.Code || got.Title != profile.Title {
			t.Fatal("credential operation changed provider definition")
		}
	}
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		if got := request(t, router, method, "/admin/providers/999999/credentials", `{"values":{}}`, 15); got.Code != 404 {
			t.Fatalf("missing provider: %d", got.Code)
		}
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("credential operation retained a connection")
	}
}

func TestHTTPCredentialSetsUseOneQuery(t *testing.T) {
	router, pool, counter, groupID := fixture(t)
	rows, err := pool.Query(t.Context(), `INSERT INTO providers(group_id,title,code,is_active,credentials)
		SELECT $1, 'Provider ' || n, 'P_' || n, FALSE,
		CASE WHEN n % 2 = 0 THEN '{"token":"set-value"}'::jsonb ELSE NULL END FROM generate_series(1,100) n RETURNING id`, groupID)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 10, 100} {
		query := url.Values{}
		for _, id := range ids[:size] {
			query.Add("ids", strconv.FormatInt(id, 10))
		}
		counter.Count.Store(0)
		response := request(t, router, "GET", "/admin/providers/batch/credentials?"+query.Encode(), "", auth.Read)
		got := data[[]providercredentials.Response](t, response, 200)
		if len(got) != size || counter.Count.Load() != 1 || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("size=%d returned=%d queries=%d", size, len(got), counter.Count.Load())
		}
		seen := make(map[int64]bool)
		for _, item := range got {
			seen[item.ProviderID] = true
		}
		for _, id := range ids[:size] {
			if !seen[id] {
				t.Fatal("credential set omitted requested provider")
			}
		}
	}
	if got := data[[]providercredentials.Response](t, request(t, router, "GET", fmt.Sprintf("/admin/providers/batch/credentials?ids=%d&ids=%d&ids=999999", ids[0], ids[0]), "", auth.Read), 200); len(got) != 1 {
		t.Fatal("set did not omit duplicates and missing providers")
	}
	if got := data[[]providercredentials.Response](t, request(t, router, "GET", "/admin/providers/batch/credentials?ids=999999", "", auth.Read), 200); got == nil || len(got) != 0 {
		t.Fatal("empty match was not an array")
	}
}

func TestHTTPCredentialsAuthAndValidationBeforeStorage(t *testing.T) {
	router, _, counter, _ := fixture(t)
	for _, route := range []struct {
		method, path string
		mask         uint64
	}{
		{"GET", "/admin/providers/0/credentials", auth.Read},
		{"PUT", "/admin/providers/0/credentials", auth.Update},
		{"DELETE", "/admin/providers/0/credentials", auth.Delete},
		{"GET", "/admin/providers/batch/credentials?ids=0", auth.Read},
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
				t.Fatalf("credential scope: %d want=%d", response.Code, credentials.status)
			}
		}
	}
	for _, body := range []string{`null`, `{}`, `{"values":{" ":"invalid"}}`, `{"values":{"token":1}}`, `{"values":[]}`, `{"values":{},"provider_id":1}`, `{"values":{}} {}`} {
		if got := request(t, router, "PUT", "/admin/providers/1/credentials", body, auth.Update); got.Code != 400 || counter.Count.Load() != 0 {
			t.Fatalf("invalid credentials reached SQL: %d %s", got.Code, got.Body.String())
		}
	}
	for _, query := range []string{"", "?ids=0", "?ids=invalid", "?ids=1" + strings.Repeat("&ids=1", 100)} {
		if got := request(t, router, "GET", "/admin/providers/batch/credentials"+query, "", auth.Read); got.Code != 400 || counter.Count.Load() != 0 {
			t.Fatal("invalid credential set reached storage")
		}
	}
}
