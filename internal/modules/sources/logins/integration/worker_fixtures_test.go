//go:build integration

package integration_test

import (
	"os"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	loginruns "github.com/PapilioVPN/price-api/internal/modules/sources/logins/httpapi/runs"
)

func startWorker(t *testing.T, f loginRuntime, shutdown time.Duration) *asynq.Server {
	t.Helper()
	options, err := asynq.ParseRedisURI(os.Getenv("TEST_PRICE_JOBS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	worker := asynq.NewServer(options, asynq.Config{Concurrency: 1, Queues: map[string]int{f.config.Queue: 1},
		TaskCheckInterval: 10 * time.Millisecond, ShutdownTimeout: shutdown})
	if err := worker.Start(f.mux); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(worker.Shutdown)
	return worker
}

func inspector(t *testing.T) *asynq.Inspector {
	t.Helper()
	options, err := asynq.ParseRedisURI(os.Getenv("TEST_PRICE_JOBS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	value := asynq.NewInspector(options)
	t.Cleanup(func() { _ = value.Close() })
	return value
}

func awaitState(t *testing.T, i *asynq.Inspector, run loginruns.Response, state asynq.TaskState) *asynq.TaskInfo {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		info, err := i.GetTaskInfo(run.Queue, run.TaskID)
		if err == nil && info.State == state {
			return info
		}
		if time.Now().After(deadline) {
			t.Fatalf("job did not reach %v: info=%+v error=%v", state, info, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
