// Package engine composes source execution, its task handlers and request API.
package engine

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.uber.org/fx"

	chartredis "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/commands"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/execution"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/extraction"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/queries"
	engineobservations "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/httpapi/observations"
	engineruns "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/httpapi/runs"
	enginequeue "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/asynq"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/httpgateway"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/postgres"
	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/tasks"
	settingscommands "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/commands"
	settingsservices "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/services"
	loginrecovery "github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/recovery"
	loginqueue "github.com/PapilioVPN/price-api/internal/modules/sources/logins/infra/asynq"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

var Module = fx.Module("engine",
	fx.Provide(fx.Annotate(newSchedule, fx.As(new(settingscommands.EngineScheduler)), fx.As(fx.Self()))),
	fx.Provide(newConfigurationCache),
	fx.Provide(newRepository, newStore, newExecutor, newExtraction, newSingleQuery, newCollectionQuery, newSinglePipeline, newCollectionPipeline, newQueue, newSingleRuns, newCollectionRuns, fx.Private),
	fx.Invoke(registerTasks, registerRoutes, registerObservationRoutes, registerSchedule),
)

func newRepository(pool *pgxpool.Pool) postgres.Repository { return postgres.Repository{DB: pool} }

type priceStoreParams struct {
	fx.In
	Client  *redis.Client
	Candles *chartredis.Buffer `optional:"true"`
}

func newStore(p priceStoreParams) enginestore.Repository {
	return enginestore.Repository{Client: p.Client, Candles: p.Candles}
}
func newExecutor(client *http.Client, cfg settings.EngineConfig) *execution.Executor {
	return &execution.Executor{Gateway: httpgateway.Client{HTTP: client, MaxResponseBytes: cfg.MaxResponseBytes}}
}
func newExtraction() *extraction.Processor { return &extraction.Processor{} }
func newSinglePipeline(query queries.Single, store enginestore.Repository, http *execution.Executor, extract *extraction.Processor) pipelines.Single {
	return pipelines.Single{Configurations: query, Store: store, HTTP: http, Extraction: extract}
}
func newCollectionPipeline(query queries.Collection, store enginestore.Repository, http *execution.Executor, extract *extraction.Processor) pipelines.Collection {
	return pipelines.Collection{Configurations: query, Store: store, HTTP: http, Extraction: extract}
}

type configurationCacheResult struct {
	fx.Out
	Store       *enginestore.ConfigurationCache
	Invalidator cache.Forgetter `name:"engine_configuration"`
}

func newConfigurationCache(client *redis.Client, cfg settings.EngineConfig) configurationCacheResult {
	store := &enginestore.ConfigurationCache{Client: client, Key: "pricing:engine:configuration:v2", TTL: cfg.ConfigurationCacheTTL}
	return configurationCacheResult{Store: store, Invalidator: store}
}

func newSingleQuery(repository postgres.Repository, store *enginestore.ConfigurationCache) queries.Single {
	return queries.Single{Repository: repository, Cache: store}
}

func newCollectionQuery(repository postgres.Repository, store *enginestore.ConfigurationCache) queries.Collection {
	return queries.Collection{Repository: repository, Cache: store}
}
func newQueue(client *asynq.Client, cfg settings.EngineConfig) enginequeue.Client {
	return enginequeue.Client{Queue: client, QueueName: cfg.Queue, Timeout: cfg.Timeout, Retention: cfg.Retention, MaxRetry: cfg.MaxRetry}
}
func newSingleRuns(queue enginequeue.Client) commands.SingleRuns {
	return commands.SingleRuns{Queue: queue}
}
func newCollectionRuns(queue enginequeue.Client, cfg settings.HTTPConfig) commands.CollectionRuns {
	return commands.CollectionRuns{Queue: queue, MaxBatchSize: cfg.MaxBatchSize}
}
func registerTasks(mux *asynq.ServeMux, single pipelines.Single, collection pipelines.Collection, settings settingsservices.Single, httpCfg settings.HTTPConfig, one loginrecovery.Single, many loginrecovery.Collection, queue enginequeue.Client) {
	mux.Handle(enginequeue.TypeSingle, tasks.SingleHandler{Pipeline: single, Recovery: one})
	mux.Handle(enginequeue.TypeCollection, tasks.CollectionHandler{Pipeline: collection, Settings: settings, Recovery: many, MaxBatchSize: httpCfg.MaxBatchSize})
	mux.Handle(enginequeue.TypeActive, tasks.ActiveHandler{Pipeline: collection, Settings: settings, Recovery: many})
	mux.Handle(enginequeue.TypeProvider, tasks.ProviderHandler{Pipeline: collection, Settings: settings, Recovery: many})
	mux.Handle(enginequeue.TypeScheduled, tasks.ScheduledHandler{Pipeline: collection, Settings: settings, Recovery: many})
	mux.Handle(loginqueue.TypeSucceeded, tasks.LoginSucceededHandler{Queue: queue})
	mux.Handle(enginequeue.TypeRefetch, tasks.RefetchHandler{Pipeline: collection, Settings: settings})
}
func registerRoutes(router chi.Router, single commands.SingleRuns, collection commands.CollectionRuns, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	engineruns.RegisterRoutes(router, engineruns.Single{Service: single}, engineruns.Collection{Service: collection, MaxBodyBytes: httpCfg.MaxBodyBytes},
		[]byte(authCfg.Key), authCfg.PricingScope, httpCfg.RequestTimeout)
}

type scheduleParams struct {
	fx.In
	Redis  *redis.Client `name:"jobs"`
	Policy enginequeue.Client
}

func newSchedule(p scheduleParams) *enginequeue.Schedule {
	return &enginequeue.Schedule{Scheduler: asynq.NewSchedulerFromRedisClient(p.Redis, nil), Policy: p.Policy}
}

func registerSchedule(lifecycle fx.Lifecycle, schedule *enginequeue.Schedule, service settingsservices.Single, cfg settings.EngineConfig) {
	loader := commands.Schedules{Settings: service, Schedule: schedule}
	lifecycle.Append(fx.Hook{
		OnStart: func(startCtx context.Context) error {
			ctx, cancel := context.WithTimeout(startCtx, cfg.Timeout)
			defer cancel()
			if err := loader.Load(ctx); err != nil {
				return err
			}
			return schedule.Scheduler.Start()
		},
		OnStop: func(context.Context) error {
			schedule.Scheduler.Shutdown()
			return nil
		},
	})
}

func registerObservationRoutes(router chi.Router, store enginestore.Repository, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	engineobservations.RegisterRoutes(router, engineobservations.Single{Store: store}, engineobservations.Collection{Store: store, MaxBatchSize: httpCfg.MaxBatchSize}, []byte(authCfg.Key), authCfg.PricingScope, httpCfg.RequestTimeout)
}
