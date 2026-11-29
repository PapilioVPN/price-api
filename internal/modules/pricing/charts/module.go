// Package charts composes temporary sample capture and native candle persistence.
package charts

import (
	"context"

	"github.com/go-chi/chi/v5"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.uber.org/fx"

	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/commands"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/queries"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/httpapi"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/httpapi/history"
	chartqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/asynq"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/postgres"
	chartredis "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/tasks"
	"github.com/PapilioVPN/price-api/internal/settings"
)

var Module = fx.Module("charts",
	fx.Provide(newBuffer),
	fx.Provide(newFlush, newCompaction, fx.Private),
	fx.Invoke(register, registerRoutes, registerHistoryRoutes),
)

func newBuffer(lifecycle fx.Lifecycle, client *redis.Client, cfg settings.ChartsConfig) *chartredis.Buffer {
	buffer := &chartredis.Buffer{Client: client, Key: "pricing:charts:pending", ScanCount: cfg.BatchSize}
	lifecycle.Append(fx.Hook{OnStart: buffer.IndexExisting})
	return buffer
}

func registerRoutes(router chi.Router, queue *asynq.Client, cfg settings.ChartsConfig, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	httpapi.RegisterRoutes(router, commands.Requests{Queue: chartqueue.Client{Queue: queue, Policy: cfg}}, cfg, httpCfg, authCfg)
}
func newFlush(pool *pgxpool.Pool, buffer *chartredis.Buffer, cfg settings.ChartsConfig) *commands.Flush {
	return &commands.Flush{Pending: buffer, Candles: postgres.Repository{DB: pool}, Interval: cfg.Interval, BatchSize: cfg.BatchSize}
}

func newCompaction(pool *pgxpool.Pool, cfg settings.ChartsConfig) commands.Compact {
	return commands.Compact{Store: postgres.Repository{DB: pool}, BaseInterval: cfg.Interval,
		MinuteKeep: cfg.History.MinuteKeep, HourKeep: cfg.History.HourKeep, BatchSize: cfg.BatchSize}
}

type registration struct {
	fx.In
	Jobs      *redis.Client `name:"jobs"`
	Mux       *asynq.ServeMux
	Command   *commands.Flush
	Compact   commands.Compact
	Config    settings.ChartsConfig
	Lifecycle fx.Lifecycle
}

func register(p registration) {
	p.Mux.Handle(chartqueue.TypeFlush, tasks.FlushHandler{Command: p.Command})
	p.Mux.Handle(chartqueue.TypeCompact, tasks.CompactHandler{Command: p.Compact})
	scheduler := asynq.NewSchedulerFromRedisClient(p.Jobs, nil)
	p.Lifecycle.Append(fx.Hook{
		OnStart: func(context.Context) error {
			_, err := scheduler.Register("@every "+p.Config.FlushInterval.String(), asynq.NewTask(chartqueue.TypeFlush, nil),
				asynq.Queue(p.Config.Queue), asynq.Timeout(p.Config.Timeout), asynq.MaxRetry(p.Config.MaxRetry),
				asynq.Retention(p.Config.Retention), asynq.Unique(p.Config.Timeout+p.Config.FlushInterval))
			if err != nil {
				return err
			}
			_, err = scheduler.Register("@every "+p.Config.History.CompactionInterval.String(), asynq.NewTask(chartqueue.TypeCompact, nil),
				asynq.Queue(p.Config.Queue), asynq.Timeout(p.Config.Timeout), asynq.MaxRetry(p.Config.MaxRetry),
				asynq.Retention(p.Config.Retention), asynq.Unique(p.Config.Timeout+p.Config.History.CompactionInterval))
			if err != nil {
				return err
			}
			return scheduler.Start()
		},
		OnStop: func(context.Context) error { scheduler.Shutdown(); return nil },
	})
}

func registerHistoryRoutes(router chi.Router, pool *pgxpool.Pool, cache *redis.Client, buffer *chartredis.Buffer, cfg settings.ChartsConfig, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	periods := make(map[string]queries.Period, len(cfg.Periods))
	for name, period := range cfg.Periods {
		periods[name] = queries.Period{Span: period.Span, Interval: period.Interval, Months: period.Months}
	}
	query := queries.Reads{Periods: periods, Store: postgres.Repository{DB: pool}, Prices: pricestore.Repository{Client: cache}, Pending: buffer, BaseInterval: cfg.Interval, MaxReadCandles: cfg.MaxReadCandles}
	history.RegisterRoutes(router, history.Handler{Query: query}, []byte(authCfg.Key), authCfg.PricingScope, httpCfg.RequestTimeout)
	history.RegisterPublicRoutes(router, history.Public{Query: query}, httpCfg.RequestTimeout)
}
