package auth_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func TestCoreAccessTokenScopeMask(t *testing.T) {
	key := []byte(strings.Repeat("a", 32))
	for _, test := range []struct {
		name   string
		change func(jwt.MapClaims)
		key    []byte
		status int
	}{
		{"system read", func(c jwt.MapClaims) {}, key, 204},
		{"combined mask", func(c jwt.MapClaims) { c["data"] = map[string]any{"scopes": map[string]int{"system": 15}} }, key, 204},
		{"wrong signature", func(c jwt.MapClaims) {}, []byte(strings.Repeat("b", 32)), 401},
		{"expired", func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Minute).Unix() }, key, 401},
		{"refresh", func(c jwt.MapClaims) { c["type"] = "refresh" }, key, 401},
		{"wrong audience", func(c jwt.MapClaims) { c["aud"] = "customer" }, key, 401},
		{"missing issued at", func(c jwt.MapClaims) { delete(c, "iat") }, key, 401},
		{"missing expiry", func(c jwt.MapClaims) { delete(c, "exp") }, key, 401},
		{"wrong scope", func(c jwt.MapClaims) { c["data"] = map[string]any{"scopes": map[string]int{"pricing": 15}} }, key, 403},
		{"write without read", func(c jwt.MapClaims) { c["data"] = map[string]any{"scopes": map[string]int{"system": 2}} }, key, 403},
	} {
		t.Run(test.name, func(t *testing.T) {
			claims := jwt.MapClaims{
				"sub": "42", "aud": "admin", "type": "access", "jti": "test-token",
				"iat": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(time.Minute).Unix(),
				"data": map[string]any{"role_id": 1, "scopes": map[string]int{"system": 1}},
			}
			test.change(claims)
			token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(test.key)
			if err != nil {
				t.Fatal(err)
			}
			handler := auth.Require(key, "system", 1)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
			request := httptest.NewRequest(http.MethodGet, "/admin/health/postgres", nil)
			request.Header.Set("Authorization", "Bearer "+token)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("status = %d, want %d", response.Code, test.status)
			}
			if test.status == 204 {
				return
			}
			want := httpresponse.InvalidToken
			if test.name == "expired" {
				want = httpresponse.TokenExpired
			} else if test.status == 403 {
				want = httpresponse.PermissionRequired
			}
			var failure httpresponse.ErrorResponse[httpresponse.ErrorDetail]
			if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil || failure.Success || failure.Error.MessageCode != want {
				t.Fatal("authentication error contract", response.Body.String(), err)
			}
			if test.status == 401 && response.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Fatal("missing bearer challenge")
			}
		})
	}
}

func TestMissingTokenUsesCoreErrorCode(t *testing.T) {
	handler := auth.Require([]byte(strings.Repeat("a", 32)), "pricing", auth.Read)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("unauthenticated request reached the handler")
	}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/admin/assets", nil))
	var failure httpresponse.ErrorResponse[httpresponse.ErrorDetail]
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil || response.Code != 401 || failure.Success || failure.Error.MessageCode != httpresponse.MissingToken || response.Header().Get("WWW-Authenticate") != "Bearer" {
		t.Fatal(response.Code, response.Body.String(), err)
	}
}
