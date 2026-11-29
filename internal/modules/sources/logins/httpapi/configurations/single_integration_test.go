//go:build integration

package configurations_test

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	loginconfigurations "github.com/PapilioVPN/price-api/internal/modules/sources/logins/httpapi/configurations"
	providercredentials "github.com/PapilioVPN/price-api/internal/modules/sources/providers/httpapi/credentials"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPLoginConfigurationLifecycleAndCredentialIndependence(t *testing.T) {
	router, pool, counter, id := fixture(t)
	path := "/admin/providers/" + strconv.FormatInt(id, 10)
	data[providercredentials.Response](t, request(t, router, "PUT", path+"/credentials", `{"values":{"token":"previous"}}`, auth.Update), 200)
	var calls atomic.Int64
	remote := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer remote.Close()
	input := strings.ReplaceAll(configuration(), "https://example.invalid", remote.URL)
	counter.Count.Store(0)
	saved := data[loginconfigurations.LoginResponse](t, request(t, router, "PUT", path+"/login", input, auth.Update), 200)
	if saved.ProviderID != id || !saved.IsActive || saved.Inputs["username"] != "کاربر" || len(saved.Steps) != 2 ||
		saved.Steps[0].Request.Timeout != "2s" || saved.Steps[1].Request.Timeout != "500ms" ||
		len(saved.Steps[0].Request.Headers["X-Test"]) != 2 || len(saved.Steps[0].Request.Query["tag"]) != 2 ||
		string(saved.Steps[1].When.Match.Checks[0].Value) != "null" || len(saved.Steps[0].Success.Checks[0].Value) != 0 ||
		!saved.AutoLogin.Enabled || !saved.AutoLogin.OnMissingCredentials || saved.CreatedAt.IsZero() || counter.Count.Load() != 1 {
		t.Fatalf("configuration round trip lost data or performed extra I/O: queries=%d", counter.Count.Load())
	}
	counter.Count.Store(0)
	found := data[loginconfigurations.LoginResponse](t, request(t, router, "GET", path+"/login", "", auth.Read), 200)
	if !reflect.DeepEqual(found, saved) || counter.Count.Load() != 1 {
		t.Fatal("single read changed configuration or performed extra queries")
	}
	input = strings.Replace(input, `"is_active":true`, `"is_active":false`, 1)
	counter.Count.Store(0)
	updated := data[loginconfigurations.LoginResponse](t, request(t, router, "PUT", path+"/login", input, auth.Update), 200)
	if updated.IsActive || !updated.CreatedAt.Equal(saved.CreatedAt) || !updated.UpdatedAt.After(saved.UpdatedAt) || counter.Count.Load() != 1 {
		t.Fatal("replacement lost false/creation time or performed a preread")
	}
	counter.Count.Store(0)
	removed := data[loginconfigurations.LoginResponse](t, request(t, router, "DELETE", path+"/login", "", auth.Delete), 200)
	if !reflect.DeepEqual(removed, updated) || counter.Count.Load() != 1 {
		t.Fatal("delete changed the removed configuration or performed a preread")
	}
	if got := data[providercredentials.Response](t, request(t, router, "GET", path+"/credentials", "", auth.Read), 200); got.Values["token"] != "previous" {
		t.Fatal("configuration mutation changed credentials")
	}
	for _, method := range []string{"GET", "DELETE"} {
		if got := request(t, router, method, path+"/login", "", 15); got.Code != 404 {
			t.Fatalf("missing login: %d", got.Code)
		}
	}
	if got := request(t, router, "PUT", "/admin/providers/999999/login", configuration(), auth.Update); got.Code != 404 {
		t.Fatalf("missing provider: %d %s", got.Code, got.Body.String())
	}
	if calls.Load() != 0 || pool.Stat().AcquiredConns() != 0 {
		t.Fatal("configuration management executed remote login or retained SQL")
	}
}

func TestHTTPLoginRejectsInvalidWireInputsWithoutStorage(t *testing.T) {
	router, _, counter, id := fixture(t)
	path := "/admin/providers/" + strconv.FormatInt(id, 10) + "/login"
	for _, body := range []string{
		`null`, `{}`, strings.Replace(configuration(), `"is_active":true`, `"is_active":null`, 1),
		strings.Replace(configuration(), `"timeout":"2s"`, `"timeout":123`, 1),
		strings.Replace(configuration(), `"timeout":"2s"`, `"timeout":"invalid"`, 1),
		strings.Replace(configuration(), `"timeout":"2s"`, `"timeout":"0s"`, 1),
		strings.Replace(configuration(), `"timeout":"2s"`, `"timeout":"-1s"`, 1),
		strings.Replace(configuration(), `"method":"POST"`, `"method":"POST","unknown":1`, 1),
		strings.Replace(configuration(), `"step":"login"`, `"step":"later"`, 1),
		strings.Replace(configuration(), `"operator":"present"`, `"operator":"present","value":null`, 1),
		strings.Replace(configuration(), `"username":"کاربر"`, `"username":123`, 1),
		strings.Replace(configuration(), `"url":"https://example.invalid/login"`, `"url":"{{.Inputs"`, 1),
		configuration() + `{}`, `{"is_active":true,"provider_id":1}`, `{"is_active":true,"steps":[],"outputs":{}}`,
	} {
		got := request(t, router, "PUT", path, body, auth.Update)
		if got.Code != 400 || counter.Count.Load() != 0 {
			t.Fatalf("invalid input reached storage: %d %s", got.Code, got.Body.String())
		}
	}
	got := request(t, router, "PUT", path, `{"inputs":{"large":"`+strings.Repeat("x", 8192)+`"}}`, auth.Update)
	if got.Code != 413 || counter.Count.Load() != 0 {
		t.Fatalf("body bound: %d", got.Code)
	}
	req := httptest.NewRequest("PUT", path, strings.NewReader(configuration()))
	req.Header.Set("Authorization", "Bearer "+token(t, "source-pricing", auth.Update))
	req.Header.Set("Content-Type", "text/plain")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	if response.Code != 415 || counter.Count.Load() != 0 {
		t.Fatal("invalid media type reached storage")
	}
}
