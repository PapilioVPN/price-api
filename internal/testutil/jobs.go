//go:build integration

package testutil

import (
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/settings"
)

// Jobs provides real SDK dependencies and an isolated queue; it starts no worker.
// Tests that exercise execution explicitly start a native server with their registered mux.
func Jobs(t *testing.T) (*asynq.Client, *asynq.ServeMux, settings.LoginConfig, *http.Client) {
	t.Helper()
	redisURL := os.Getenv("TEST_PRICE_JOBS_URL")
	if redisURL == "" {
		t.Fatal("TEST_PRICE_JOBS_URL is required for integration tests")
	}
	options, err := asynq.ParseRedisURI(redisURL)
	if err != nil {
		t.Fatal(err)
	}
	client := asynq.NewClient(options)
	queue := "test-login-" + uuid.NewString()
	transport := http.DefaultTransport.(*http.Transport).Clone()
	httpClient := &http.Client{Transport: transport}
	t.Cleanup(func() {
		httpClient.CloseIdleConnections()
		inspector := asynq.NewInspector(options)
		queues, err := inspector.Queues()
		if err != nil {
			t.Errorf("list test queues: %v", err)
		} else {
			for _, name := range queues {
				if name == queue {
					if err := inspector.DeleteQueue(queue, true); err != nil {
						t.Errorf("delete test queue: %v", err)
					}
				}
			}
		}
		_ = inspector.Close()
		_ = client.Close()
	})
	return client, asynq.NewServeMux(), settings.LoginConfig{Queue: queue, Timeout: time.Second,
		Retention: time.Hour, MaxResponseBytes: 4096}, httpClient
}
