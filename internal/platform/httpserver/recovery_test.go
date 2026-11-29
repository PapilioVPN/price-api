package httpserver_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/PapilioVPN/price-api/internal/platform/httpserver"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func TestPanicUsesCoreJSONEnvelope(t *testing.T) {
	h := httpserver.Recoverer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("private internal failure") }))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/panic", nil))
	var result httpresponse.ErrorResponse[httpresponse.ErrorDetail]
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != 500 || result.Success || result.Error.MessageCode != httpresponse.ServerError || result.Error.Message != "Internal server error" {
		t.Fatal(w.Code, w.Body.String(), err)
	}
}

func TestPanicAfterHeadersAbortsRatherThanCorruptingResponse(t *testing.T) {
	for _, abort := range []bool{false, true} {
		func() {
			defer func() {
				if got := recover(); got != http.ErrAbortHandler {
					t.Fatalf("expected native abort, got %v", got)
				}
			}()
			h := httpserver.Recoverer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if abort {
					panic(http.ErrAbortHandler)
				}
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("started"))
				panic("late failure")
			}))
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/late", nil))
		}()
	}
}
