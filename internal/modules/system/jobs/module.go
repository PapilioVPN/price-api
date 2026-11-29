// Package jobs composes native background task observation and its lifecycle.
package jobs

import (
	"context"

	"github.com/go-chi/chi/v5"
	"github.com/hibiken/asynqmon"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/settings"
)

// Module owns the native read-only monitor and its Redis connection lifecycle.
var Module = fx.Module("jobs", fx.Invoke(registerMonitor))

func registerMonitor(lifecycle fx.Lifecycle, router chi.Router, cfg settings.JobsConfig, authCfg settings.AuthConfig) {
	var monitor *asynqmon.HTTPHandler
	lifecycle.Append(fx.Hook{
		OnStart: func(context.Context) error {
			var err error
			monitor, err = OpenMonitor(cfg.RedisURL)
			if err != nil {
				return err
			}
			router.With(auth.Require([]byte(authCfg.Key), "system", auth.Read)).Mount("/admin/jobs", monitor)
			return nil
		},
		OnStop: func(context.Context) error { return monitor.Close() },
	})
}
