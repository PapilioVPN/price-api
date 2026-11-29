//go:build integration

package integration_test

import (
	"sync"
	"testing"
	"time"

	"github.com/hibiken/asynq"
)

// Exercise the native dynamic scheduler rather than building a scheduling framework.
func TestNativeFiveSecondScheduleAndConfigUpdate(t *testing.T) {
	client, inspector, queue, _ := backend(t)
	provider := &scheduleProvider{spec: "@every 5s", queue: queue}
	manager, err := asynq.NewPeriodicTaskManager(asynq.PeriodicTaskManagerOpts{
		RedisUniversalClient: client, PeriodicTaskConfigProvider: provider, SyncInterval: 50 * time.Millisecond,
		SchedulerOpts: &asynq.SchedulerOpts{HeartbeatInterval: 50 * time.Millisecond, LogLevel: asynq.ErrorLevel},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Shutdown)
	await(t, 7*time.Second, func() bool {
		info, err := inspector.GetQueueInfo(queue)
		return err == nil && info.Pending > 0
	})
	provider.mu.Lock()
	provider.spec = "@every 10s"
	provider.mu.Unlock()
	await(t, 2*time.Second, func() bool {
		entries, err := inspector.SchedulerEntries()
		if err != nil {
			return false
		}
		for _, entry := range entries {
			if entry.Task.Type() == queue && entry.Spec == "@every 10s" {
				return true
			}
		}
		return false
	})
}

type scheduleProvider struct {
	mu          sync.Mutex
	spec, queue string
}

func (p *scheduleProvider) GetConfigs() ([]*asynq.PeriodicTaskConfig, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return []*asynq.PeriodicTaskConfig{{Cronspec: p.spec, Task: asynq.NewTask(p.queue, nil), Opts: []asynq.Option{asynq.Queue(p.queue)}}}, nil
}
