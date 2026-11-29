package testutil

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// ReadPage verifies the shared wire envelope without translating old payloads.
func ReadPage[T any](t testing.TB, response *httptest.ResponseRecorder, status int) httpresponse.Response[[]T, httpresponse.PagerMeta] {
	t.Helper()
	var result httpresponse.Response[[]T, httpresponse.PagerMeta]
	if response.Code != status || response.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("page response: %d %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || !result.Success || result.Data == nil || result.Meta == nil {
		t.Fatalf("page envelope: %s error=%v", response.Body.String(), err)
	}
	return result
}
