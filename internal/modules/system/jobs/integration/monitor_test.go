//go:build integration

package integration_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/system/jobs"
)

func TestNativeWorkerRetryResultAndReadOnlyMonitor(t *testing.T) {
	client, inspector, queue, url := backend(t)
	var attempts atomic.Int32
	worker := asynq.NewServerFromRedisClient(client, asynq.Config{
		Concurrency: 1, Queues: map[string]int{queue: 1}, ShutdownTimeout: time.Second,
		TaskCheckInterval: 20 * time.Millisecond, DelayedTaskCheckInterval: 20 * time.Millisecond,
		RetryDelayFunc: func(int, error, *asynq.Task) time.Duration { return 0 },
		LogLevel:       asynq.ErrorLevel,
	})
	mux := asynq.NewServeMux()
	mux.HandleFunc("test:result", func(ctx context.Context, task *asynq.Task) error {
		if attempts.Add(1) == 1 {
			return errors.New("test provider failure")
		}
		_, err := task.ResultWriter().Write([]byte(`{"value":"retained-result"}`))
		return err
	})
	if err := worker.Start(mux); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(worker.Shutdown)
	producer := asynq.NewClientFromRedisClient(client)
	info, err := producer.EnqueueContext(context.Background(), asynq.NewTask("test:result", nil),
		asynq.Queue(queue), asynq.MaxRetry(1), asynq.Timeout(time.Second), asynq.Retention(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	taskID := info.ID
	await(t, 5*time.Second, func() bool {
		info, err = inspector.GetTaskInfo(queue, taskID)
		return err == nil && info.State == asynq.TaskStateCompleted
	})
	if info.Retried != 1 || info.LastErr != "test provider failure" || !strings.Contains(string(info.Result), "retained-result") {
		t.Fatalf("SDK lost retry/error/result information: %+v", info)
	}
	monitor, err := jobs.OpenMonitor(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = monitor.Close() })
	for _, test := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/admin/jobs/", 200},
		{"GET", "/admin/jobs/api/queues/" + queue + "/completed_tasks", 200},
		{"POST", "/admin/jobs/api/queues/" + queue + ":pause", 405},
		{"DELETE", "/admin/jobs/api/queues/" + queue, 405},
	} {
		response := httptest.NewRecorder()
		monitor.ServeHTTP(response, httptest.NewRequest(test.method, test.path, nil))
		if response.Code != test.status {
			t.Fatalf("%s %s: %d %s", test.method, test.path, response.Code, response.Body.String())
		}
	}
}
