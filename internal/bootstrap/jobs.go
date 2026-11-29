package bootstrap

import (
	"context"

	"github.com/hibiken/asynq"
	"go.uber.org/fx"
)

// Registration is module-owned and completes before workers start.
// Native shutdown drains work or returns unfinished tasks to Redis before shared pools close.
func startWorkers(lifecycle fx.Lifecycle, server *asynq.Server, mux *asynq.ServeMux) {
	lifecycle.Append(fx.Hook{
		OnStart: func(context.Context) error { return server.Start(mux) },
		OnStop:  func(context.Context) error { server.Shutdown(); return nil },
	})
}
