//go:build integration

package integration_test

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

func backend(t *testing.T) (*redis.Client, *asynq.Inspector, string, string) {
	t.Helper()
	url := os.Getenv("TEST_PRICE_JOBS_URL")
	if url == "" {
		t.Fatal("TEST_PRICE_JOBS_URL is required for integration tests")
	}
	options, err := redis.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(options)
	t.Cleanup(func() { _ = client.Close() })
	inspector := asynq.NewInspectorFromRedisClient(client)
	queue := fmt.Sprintf("price-test-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		// DeleteQueue does not remove the SDK's retained-completed collection.
		if _, err := inspector.DeleteAllCompletedTasks(queue); err != nil && !errors.Is(err, asynq.ErrQueueNotFound) {
			t.Errorf("remove completed test tasks: %v", err)
		}
		if err := inspector.DeleteQueue(queue, true); err != nil && !errors.Is(err, asynq.ErrQueueNotFound) {
			t.Errorf("remove test queue: %v", err)
		}
	})
	return client, inspector, queue, url
}

func await(t *testing.T, timeout time.Duration, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if ready() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("native background operation did not finish before test deadline")
}
