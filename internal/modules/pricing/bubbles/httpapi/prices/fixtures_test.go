//go:build integration

package prices_test

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const signingKey = "bubble-settings-http-test-key"

const scope = "bubble-reference-pricing"

func token(t *testing.T, name string, mask uint64) string {
	t.Helper()
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "42", "aud": "admin", "type": "access", "jti": "bubble-settings-test",
		"iat": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(time.Minute).Unix(),
		"data": map[string]any{"scopes": map[string]uint64{name: mask}},
	}).SignedString([]byte(signingKey))
	if err != nil {
		t.Fatal(err)
	}
	return signed
}
