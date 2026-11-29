//go:build integration

package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	assethttp "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/httpapi"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func TestHTTPAssetLifecycle(t *testing.T) {
	router, pool, counter := fixture(t)
	createdResponse := request(t, router, "POST", "/admin/assets", `{"code":"GOLD_18","title":"طلا","color":"#abc","icon_url":"/gold.svg","priority":7}`, auth.Create)
	created := data[assethttp.AssetResponse](t, createdResponse, 201)
	if !created.IsActive || created.IsHidden || created.Priority != 7 || created.Color == nil || created.IconURL == nil || created.CreatedAt.IsZero() || counter.Count.Load() != 1 {
		t.Fatalf("creation lost fields/defaults: %+v queries=%d", created, counter.Count.Load())
	}
	path := "/admin/assets/" + strconv.FormatInt(created.ID, 10)
	if createdResponse.Header().Get("Location") != path {
		t.Fatal("creation did not identify the resource location")
	}
	for _, path := range []string{path, "/admin/assets/codes/GOLD_18"} {
		counter.Count.Store(0)
		found := data[assethttp.AssetResponse](t, request(t, router, "GET", path, "", auth.Read), 200)
		if found.ID != created.ID || counter.Count.Load() != 1 {
			t.Fatalf("single read: %+v queries=%d", found, counter.Count.Load())
		}
	}
	counter.Count.Store(0)
	updated := data[assethttp.AssetResponse](t, request(t, router, "PATCH", path,
		`{"is_active":false,"priority":0,"color":null,"icon_url":null}`, auth.Update), 200)
	if updated.IsActive || updated.Priority != 0 || updated.Color != nil || updated.IconURL != nil || updated.Title != created.Title ||
		updated.Code != created.Code || !updated.CreatedAt.Equal(created.CreatedAt) || counter.Count.Load() != 1 {
		t.Fatalf("patch lost field presence or performed extra queries: %+v", updated)
	}
	if response := request(t, router, "POST", "/admin/assets", `{"code":"GOLD_18","title":"Duplicate"}`, auth.Create); response.Code != 409 {
		t.Fatalf("duplicate code: %d %s", response.Code, response.Body.String())
	} else {
		var failure httpresponse.ErrorResponse[httpresponse.ErrorDetail]
		if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil || failure.Success || failure.Error.MessageCode != "asset_code_conflict" {
			t.Fatal("duplicate code lost its frontend key", response.Body.String(), err)
		}
	}
	if response := request(t, router, "GET", "/admin/assets/codes/gold_18", "", auth.Read); response.Code != 404 {
		t.Fatalf("codes must match exactly: %d", response.Code)
	}
	deleted := data[assethttp.AssetResponse](t, request(t, router, "DELETE", path, "", auth.Delete), 200)
	if deleted.ID != created.ID || deleted.IsActive {
		t.Fatalf("delete lost the removed representation: %+v", deleted)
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

func TestHTTPAssetDeletionKeepsBubbleDefinitionsIndependent(t *testing.T) {
	router, pool, counter := fixture(t)
	created := data[assethttp.AssetResponse](t, request(t, router, "POST", "/admin/assets",
		`{"code":"GOLD_18","title":"Gold"}`, auth.Create), 201)
	other := data[assethttp.AssetResponse](t, request(t, router, "POST", "/admin/assets",
		`{"code":"GOLD_24","title":"Other gold"}`, auth.Create), 201)
	if _, err := pool.Exec(t.Context(), "INSERT INTO bubbles (title, code) VALUES ($1, $2), ($3, $4)",
		"Gold bubble", created.Code, "Other bubble", other.Code); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	path := "/admin/assets/" + strconv.FormatInt(created.ID, 10)
	deleted := data[assethttp.AssetResponse](t, request(t, router, "DELETE", path, "", auth.Delete), 200)
	if deleted.ID != created.ID || counter.Count.Load() != 1 {
		t.Fatalf("delete changed its contract or added queries: %+v queries=%d", deleted, counter.Count.Load())
	}
	var count int
	var remainingCode string
	if err := pool.QueryRow(t.Context(), "SELECT count(*), min(code) FROM bubbles").Scan(&count, &remainingCode); err != nil || count != 2 || remainingCode != created.Code {
		t.Fatalf("asset deletion changed independent bubble definitions: count=%d code=%q error=%v", count, remainingCode, err)
	}
	found := data[assethttp.AssetResponse](t, request(t, router, "GET", "/admin/assets/"+strconv.FormatInt(other.ID, 10), "", auth.Read), 200)
	if found.ID != other.ID || pool.Stat().AcquiredConns() != 0 {
		t.Fatal("delete changed an unrelated asset or retained a connection")
	}
}

func TestHTTPRejectsInvalidMutationBeforeStorage(t *testing.T) {
	router, _, counter := fixture(t)
	for _, test := range []struct {
		method, path, body string
		status             int
	}{
		{"POST", "/admin/assets", `{"code":"","title":"Gold"}`, 400},
		{"POST", "/admin/assets", `{"code":"GOLD","title":"Gold","is_active":null}`, 400},
		{"POST", "/admin/assets", `{"code":"GOLD","title":"Gold","is_hidden":null}`, 400},
		{"POST", "/admin/assets", `{"code":"GOLD","title":"Gold","unknown":true}`, 400},
		{"POST", "/admin/assets", `{"code":"GOLD","title":"Gold"} {}`, 400},
		{"POST", "/admin/assets", `null`, 400},
		{"POST", "/admin/assets", `{"code":"GOLD","title":"` + strings.Repeat("a", 1100) + `"}`, 413},
		{"PATCH", "/admin/assets/1", `{}`, 400},
		{"PATCH", "/admin/assets/1", `{"code":"NEW"}`, 400},
		{"PATCH", "/admin/assets/1", `{"title":null}`, 400},
		{"PATCH", "/admin/assets/1", `{"priority":2147483648}`, 400},
		{"DELETE", "/admin/assets/not-an-id", "", 400},
		{"GET", "/admin/assets/9223372036854775808", "", 400},
		{"GET", "/admin/assets/0", "", 400},
	} {
		t.Run(test.method+test.path+test.body[:min(len(test.body), 30)], func(t *testing.T) {
			counter.Count.Store(0)
			response := request(t, router, test.method, test.path, test.body, 15)
			if response.Code != test.status || counter.Count.Load() != 0 {
				t.Fatalf("invalid request reached storage: status=%d body=%s queries=%d", response.Code, response.Body.String(), counter.Count.Load())
			}
			if test.status == 400 {
				var failure httpresponse.ErrorResponse[httpresponse.ValidationError]
				if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil || failure.Success || failure.Error.MessageCode != httpresponse.InvalidInput || failure.Error.Loc == nil {
					t.Fatal("invalid input lost Core error contract", response.Body.String(), err)
				}
				if test.body == `{"code":"","title":"Gold"}` && (len(failure.Error.Loc) != 1 || string(failure.Error.Loc[0]) != `"code"`) {
					t.Fatal("invalid code lost its field location", failure.Error.Loc)
				}
			}
		})
	}
	req := httptest.NewRequest("POST", "/admin/assets", strings.NewReader(`{"code":"GOLD","title":"Gold"}`))
	req.Header.Set("Authorization", "Bearer "+token(t, "pricing", auth.Create))
	req.Header.Set("Content-Type", "text/plain")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	if response.Code != 415 || counter.Count.Load() != 0 {
		t.Fatalf("unsupported media type reached storage: %d", response.Code)
	}
}

func TestHTTPCodeReadsDecodeOnce(t *testing.T) {
	router, _, _ := fixture(t)
	for _, code := range []string{"batch", "codes", "GOLD/18", "%2F", "%", "طلای ۱۸"} {
		created := data[assethttp.AssetResponse](t, request(t, router, "POST", "/admin/assets",
			`{"code":"`+code+`","title":"Gold"}`, auth.Create), 201)
		found := data[assethttp.AssetResponse](t, request(t, router, "GET", "/admin/assets/codes/"+url.PathEscape(code), "", auth.Read), 200)
		if found.ID != created.ID || found.Code != code {
			t.Fatalf("code was changed by HTTP decoding: %+v", found)
		}
	}
}

func TestHTTPDeadlineAndCancellationDoNotPersistMutation(t *testing.T) {
	router, pool, _ := fixture(t)
	for _, canceled := range []bool{false, true} {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		if canceled {
			cancel()
			ctx, cancel = context.WithCancel(context.Background())
			cancel()
		}
		req := httptest.NewRequest("POST", "/admin/assets", strings.NewReader(`{"code":"STOPPED","title":"Stopped"}`)).WithContext(ctx)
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
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM assets").Scan(&count); err != nil || count != 0 || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("interrupted HTTP mutation persisted or retained a connection: %d, %v", count, err)
	}
}

func TestHTTPConfiguredTimeoutReleasesPoolWait(t *testing.T) {
	router, pool, _ := fixture(t)
	// The native fixture has one connection. Holding it forces acquisition to wait.
	connection, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Release()
	response := request(t, router, "GET", "/admin/assets/1", "", auth.Read)
	if response.Code != 504 || !strings.Contains(response.Body.String(), "Request timed out") {
		t.Fatalf("configured deadline did not cancel acquisition: %d %s", response.Code, response.Body.String())
	}
	connection.Release()
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("timed-out request retained a connection")
	}
}

func TestHTTPDoesNotExposeStorageErrors(t *testing.T) {
	router, pool, _ := fixture(t)
	if _, err := pool.Exec(context.Background(), "ALTER TABLE assets RENAME TO unavailable_assets"); err != nil {
		t.Fatal(err)
	}
	response := request(t, router, "GET", "/admin/assets/1", "", auth.Read)
	if response.Code != 500 || strings.Contains(response.Body.String(), "relation") || !strings.Contains(response.Body.String(), "Internal server error") {
		t.Fatalf("storage failure leaked into the wire contract: %d %s", response.Code, response.Body.String())
	}
}
