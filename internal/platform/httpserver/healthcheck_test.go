package httpserver_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/platform/httpserver"
)

func TestContainerHealthChecksDependencyStatus(t *testing.T) {
	for _, test := range []struct {
		body    string
		status  int
		healthy bool
	}{
		{`{"success":true,"data":{"status":"ok"}}`, 200, true},
		{`{"success":true,"data":{"status":"nok"}}`, 200, false},
		{`{"success":false,"data":{"status":"ok"}}`, 200, false},
		{`invalid`, 200, false},
		{`{"success":true,"data":{"status":"ok"}}`, 500, false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = w.Write([]byte(test.body))
		}))
		err := httpserver.CheckHealth(context.Background(), server.URL, time.Second)
		server.Close()
		if (err == nil) != test.healthy {
			t.Fatalf("body=%s status=%d error=%v", test.body, test.status, err)
		}
	}
}
