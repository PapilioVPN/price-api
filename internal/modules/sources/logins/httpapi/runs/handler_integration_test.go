//go:build integration

package runs_test

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	loginconfigurations "github.com/PapilioVPN/price-api/internal/modules/sources/logins/httpapi/configurations"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

func TestHTTPLoginRunValidatesPermissionConfigurationAndQueueFailure(t *testing.T) {
	f := newRuntime(t)
	path := fmt.Sprintf("/admin/providers/%d/login", f.providerID)
	for _, test := range []struct {
		value  string
		status int
	}{
		{"", 401}, {token(t, "system", 15), 403}, {token(t, "source-pricing", auth.Read|auth.Update|auth.Delete), 403},
	} {
		req := httptest.NewRequest("POST", path+"/runs", nil)
		if test.value != "" {
			req.Header.Set("Authorization", "Bearer "+test.value)
		}
		response := httptest.NewRecorder()
		f.router.ServeHTTP(response, req)
		if response.Code != test.status || f.counter.Count.Load() != 0 {
			t.Fatal("unauthorized run reached storage")
		}
	}
	if got := request(t, f.router, "POST", "/admin/providers/0/login/runs", "", auth.Create); got.Code != 400 || f.counter.Count.Load() != 0 {
		t.Fatal("invalid run reached storage")
	}
	if got := request(t, f.router, "POST", path+"/runs", "", auth.Create); got.Code != 404 {
		t.Fatal("unconfigured login was queued")
	}
	inactive := strings.Replace(configuration(), `"is_active":true`, `"is_active":false`, 1)
	data[loginconfigurations.LoginResponse](t, request(t, f.router, "PUT", path, inactive, auth.Update), 200)
	if got := request(t, f.router, "POST", path+"/runs", "", auth.Create); got.Code != 409 {
		t.Fatal("inactive login was queued")
	}
	data[loginconfigurations.LoginResponse](t, request(t, f.router, "PUT", path, configuration(), auth.Update), 200)
	if err := f.client.Close(); err != nil {
		t.Fatal(err)
	}
	if got := request(t, f.router, "POST", path+"/runs", "", auth.Create); got.Code != 503 {
		t.Fatalf("queue error: %d %s", got.Code, got.Body.String())
	}
}
