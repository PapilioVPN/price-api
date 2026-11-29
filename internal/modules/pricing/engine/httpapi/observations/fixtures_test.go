//go:build integration

package observations_test

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const key = "engine-native-http-test-key"

func token(t *testing.T, scope string, mask uint64) string {
	t.Helper()
	value, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "1", "aud": "admin", "type": "access", "jti": "engine-test",
		"iat": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(time.Minute).Unix(), "data": map[string]any{"scopes": map[string]uint64{scope: mask}}}).SignedString([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	return value
}
