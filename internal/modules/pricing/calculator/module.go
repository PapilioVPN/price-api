// Package calculator composes asset pricing pipelines, task handlers and execution requests.
package calculator

import (
	"context"

	bridgepublisher "github.com/PapilioVPN/go-bridge/brokers/nats/publisher"
	"github.com/PapilioVPN/go-bridge/brokers/outbox"
	"github.com/nats-io/nats.go"

	chartredis "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/redis"
	"github.com/go-chi/chi/v5"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/calculation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/pipelines"
	calculatorservices "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/services"
	calculatorprices "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/prices"
	publicprices "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/public"
	calculatorruns "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/runs"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/sockets"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
	pricebridge "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/bridge"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/postgres"
	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/tasks"
	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/redis"
	settingsservices "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/services"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

var Module = fx.Module("calculator",
	fx.Provide(fx.Annotate(newSchedule, fx.As(new(settingsservices.AssetScheduler)), fx.As(fx.Self()))),
	fx.Provide(newConfigurationCache),
	fx.Provide(newPricePublisher, fx.Private),
	fx.Provide(fx.Annotate(newNotifications, fx.As(new(calculatorservices.PricePublisher)))),
	fx.Provide(newCalculation, newSingleQuery, newCollectionQuery, newRepository, newStore, newQuotes, newSinglePipeline, newCollectionPipeline, newQueue, newSingleRuns, newCollectionRuns, fx.Private),
	fx.Invoke(registerBridge, registerTasks, registerRoutes, registerPriceRoutes, registerSocketRoutes, registerSchedule),
)

func newRepository(pool *pgxpool.Pool) postgres.Repository { return postgres.Repository{DB: pool} }

type priceStoreParams struct {
	fx.In
	Client  *redis.Client
	Candles *chartredis.Buffer `optional:"true"`
}

func newStore(p priceStoreParams) pricestore.Repository {
	return pricestore.Repository{Client: p.Client, Candles: p.Candles}
}
func newQuotes(client *redis.Client) enginestore.Repository {
	return enginestore.Repository{Client: client}
}
func newSinglePipeline(query calculatorservices.Single, quotes enginestore.Repository, store pricestore.Repository, calculator *calculation.Calculator) pipelines.Single {
	return pipelines.Single{Calculator: calculator, Configurations: query, Quotes: quotes, Store: store}
}
func newCollectionPipeline(query calculatorservices.Collection, quotes enginestore.Repository, store pricestore.Repository, calculator *calculation.Calculator) pipelines.Collection {
	return pipelines.Collection{Calculator: calculator, Configurations: query, Quotes: quotes, Store: store}
}

type configurationCacheResult struct {
	fx.Out
	Store       *pricestore.ConfigurationCache
	Invalidator cache.Forgetter `name:"calculator_configuration"`
}

func newConfigurationCache(client *redis.Client, cfg settings.CalculatorConfig) configurationCacheResult {
	store := &pricestore.ConfigurationCache{Client: client, Key: "pricing:calculator:configuration", TTL: cfg.ConfigurationCacheTTL}
	return configurationCacheResult{Store: store, Invalidator: store}
}

func newSingleQuery(repository postgres.Repository, store *pricestore.ConfigurationCache) calculatorservices.Single {
	return calculatorservices.Single{Repository: repository, Cache: store}
}

func newCollectionQuery(repository postgres.Repository, store *pricestore.ConfigurationCache) calculatorservices.Collection {
	return calculatorservices.Collection{Repository: repository, Cache: store}
}

func newQueue(client *asynq.Client, cfg settings.CalculatorConfig) calculatorqueue.Client {
	return calculatorqueue.Client{Queue: client, QueueName: cfg.Queue, Timeout: cfg.Timeout, Retention: cfg.Retention, MaxRetry: cfg.MaxRetry}
}
func newSingleRuns(queue calculatorqueue.Client) calculatorservices.SingleRuns {
	return calculatorservices.SingleRuns{Queue: queue}
}
func newCollectionRuns(queue calculatorqueue.Client, cfg settings.HTTPConfig) calculatorservices.CollectionRuns {
	return calculatorservices.CollectionRuns{Queue: queue, MaxBatchSize: cfg.MaxBatchSize}
}
func registerTasks(mux *asynq.ServeMux, single pipelines.Single, collection pipelines.Collection, cfg settings.HTTPConfig, repository postgres.Repository, schedule *calculatorqueue.Schedule, events calculatorqueue.Client, publisher calculatorservices.PricePublisher) {
	mux.Handle(calculatorqueue.TypeSingle, tasks.SingleHandler{Pipeline: single, Events: events, Publisher: publisher})
	mux.Handle(calculatorqueue.TypeCollection, tasks.CollectionHandler{Pipeline: collection, Events: events, Publisher: publisher, MaxBatchSize: cfg.MaxBatchSize})
	mux.Handle(calculatorqueue.TypeActive, tasks.ActiveHandler{Pipeline: collection, Events: events, Publisher: publisher})
	mux.Handle(calculatorqueue.TypeScheduled, tasks.ScheduledHandler{Pipeline: single, Events: events, Publisher: publisher, Configurations: repository, Schedule: schedule})
}
func registerRoutes(router chi.Router, single calculatorservices.SingleRuns, collection calculatorservices.CollectionRuns, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	calculatorruns.RegisterRoutes(router, calculatorruns.Single{Service: single}, calculatorruns.Collection{Service: collection, MaxBodyBytes: httpCfg.MaxBodyBytes},
		[]byte(authCfg.Key), authCfg.PricingScope, httpCfg.RequestTimeout)
}

type scheduleParams struct {
	fx.In
	Redis  *redis.Client `name:"jobs"`
	Policy calculatorqueue.Client
}

func newSchedule(p scheduleParams) *calculatorqueue.Schedule {
	return &calculatorqueue.Schedule{Scheduler: asynq.NewSchedulerFromRedisClient(p.Redis, nil), Policy: p.Policy}
}

func registerSchedule(lifecycle fx.Lifecycle, schedule *calculatorqueue.Schedule, repository postgres.Repository, cfg settings.CalculatorConfig) {
	loader := calculatorservices.Schedules{Repository: repository, Schedule: schedule}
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

func registerPriceRoutes(router chi.Router, store pricestore.Repository, catalog services.Catalog, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	calculatorprices.RegisterRoutes(router, calculatorprices.Single{Store: store}, calculatorprices.Collection{Store: store, MaxBatchSize: httpCfg.MaxBatchSize}, []byte(authCfg.Key), authCfg.PricingScope, httpCfg.RequestTimeout)
	publicprices.RegisterRoutes(router, publicprices.Single{Query: calculatorservices.PublicSingle{Catalog: catalog, Prices: store}}, publicprices.Collection{Query: calculatorservices.PublicCollection{Catalog: catalog, Prices: store}}, httpCfg.RequestTimeout)
}

func newPricePublisher(pool *pgxpool.Pool, cfg settings.BridgeConfig) (*pricebridge.Publisher, error) {
	publisher := &pricebridge.Publisher{Pool: pool}
	if cfg.Enabled {
		route, err := outbox.New[pricebridge.Price](outbox.Config{Key: pricebridge.RouteKey, Table: pricebridge.OutboxTable})
		if err != nil {
			return nil, err
		}
		publisher.Route = route
	}
	return publisher, nil
}

// The calculator owns the outgoing relay; workers stop before this hook runs.
func registerBridge(lifecycle fx.Lifecycle, publisher *pricebridge.Publisher, cfg settings.BridgeConfig, httpCfg settings.HTTPConfig, shutdown fx.Shutdowner) {
	if !cfg.Enabled {
		return
	}
	relay := &pricebridge.Relay{
		Prices: publisher,
		Config: bridgepublisher.Config{URL: cfg.URL, Subject: cfg.Subject, Stream: cfg.Stream,
			Options: []nats.Option{nats.Timeout(cfg.ConnectTimeout)}},
		CloseTimeout: httpCfg.ShutdownTimeout,
		Failed:       func() { _ = shutdown.Shutdown(fx.ExitCode(1)) },
	}
	lifecycle.Append(fx.Hook{OnStart: relay.Start, OnStop: relay.Stop})
}

type notificationParams struct {
	fx.In
	Bridge  *pricebridge.Publisher
	Client  *redis.Client
	Catalog services.Catalog
	Config  settings.WebSocketConfig `optional:"true"`
}

func newNotifications(p notificationParams) calculatorservices.Notifications {
	n := calculatorservices.Notifications{Bridge: p.Bridge, Catalog: p.Catalog}
	if p.Config.Enabled {
		n.Updates = pricestore.Updates{Client: p.Client, Channel: p.Config.Channel, EncodePrivate: sockets.EncodePrivate}
	}
	return n
}

type socketParams struct {
	fx.In
	Lifecycle fx.Lifecycle
	Router    chi.Router
	Client    *redis.Client
	Auth      settings.AuthConfig
	Config    settings.WebSocketConfig `optional:"true"`
}

func registerSocketRoutes(p socketParams) error {
	if !p.Config.Enabled {
		return nil
	}
	handler, err := sockets.New(p.Client, p.Config)
	if err != nil {
		return err
	}
	handler.RegisterRoutes(p.Router, []byte(p.Auth.Key), p.Auth.PricingScope)
	p.Lifecycle.Append(fx.Hook{OnStop: handler.Close})
	return nil
}

func newCalculation() *calculation.Calculator { return new(calculation.Calculator) }
