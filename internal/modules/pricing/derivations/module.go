// Package derivations composes asset-to-asset pricing configuration management.
package derivations

import (
	chartredis "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/redis"
	"github.com/go-chi/chi/v5"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.uber.org/fx"

	assetstore "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/infra/postgres"
	calculatorcommands "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/commands"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/commands"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/httpapi"
	derivationruns "github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/httpapi/runs"
	derivationqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/infra/asynq"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/tasks"
	"github.com/PapilioVPN/price-api/internal/settings"
)

var Module = fx.Module("pricing-derivations",
	fx.Provide(newRepository, newSingle, newCollection, newConfigurations, newPrices, newSinglePipeline, newCollectionPipeline, newQueue, newPriceEvents, newSingleRuns, newCollectionRuns, fx.Private),
	fx.Invoke(registerRoutes, registerTasks, registerRunRoutes),
)

func newRepository(pool *pgxpool.Pool) postgres.Repository { return postgres.Repository{DB: pool} }

func newSingle(repository postgres.Repository, assets assetstore.Repository) services.Single {
	return services.Single{Repository: repository, Assets: assets}
}

func newCollection(repository postgres.Repository, assets assetstore.Repository) services.Collection {
	return services.Collection{Repository: repository, Assets: assets}
}

func registerRoutes(router chi.Router, single services.Single, collection services.Collection, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	httpapi.RegisterRoutes(router,
		httpapi.Single{Service: single, MaxBodyBytes: httpCfg.MaxBodyBytes},
		httpapi.Collection{Service: collection, MaxBatchSize: httpCfg.MaxBatchSize, MaxBodyBytes: httpCfg.MaxBodyBytes},
		[]byte(authCfg.Key), authCfg.PricingScope, httpCfg.RequestTimeout)
}

func newConfigurations(pool *pgxpool.Pool) postgres.Configurations {
	return postgres.Configurations{DB: pool}
}

type priceStoreParams struct {
	fx.In
	Client  *redis.Client
	Candles *chartredis.Buffer `optional:"true"`
}

func newPrices(p priceStoreParams) pricestore.Repository {
	return pricestore.Repository{Client: p.Client, Candles: p.Candles}
}
func newSinglePipeline(cfg postgres.Configurations, prices pricestore.Repository) pipelines.Single {
	return pipelines.Single{Configurations: cfg, Prices: prices}
}
func newCollectionPipeline(cfg postgres.Configurations, prices pricestore.Repository) pipelines.Collection {
	return pipelines.Collection{Configurations: cfg, Prices: prices}
}

// Derived prices use the existing asset-pricing queue and its explicit YAML policy.
func newQueue(client *asynq.Client, cfg settings.CalculatorConfig) derivationqueue.Client {
	return derivationqueue.Client{Queue: client, QueueName: cfg.Queue, Timeout: cfg.Timeout, Retention: cfg.Retention, MaxRetry: cfg.MaxRetry}
}
func newPriceEvents(client *asynq.Client, cfg settings.CalculatorConfig) calculatorqueue.Client {
	return calculatorqueue.Client{Queue: client, QueueName: cfg.Queue, Timeout: cfg.Timeout, Retention: cfg.Retention, MaxRetry: cfg.MaxRetry}
}
func newSingleRuns(queue derivationqueue.Client) commands.SingleRuns {
	return commands.SingleRuns{Queue: queue}
}
func newCollectionRuns(queue derivationqueue.Client, cfg settings.HTTPConfig) commands.CollectionRuns {
	return commands.CollectionRuns{Queue: queue, MaxBatchSize: cfg.MaxBatchSize}
}
func registerTasks(mux *asynq.ServeMux, single pipelines.Single, collection pipelines.Collection, events calculatorqueue.Client, publisher calculatorcommands.PricePublisher, cfg settings.HTTPConfig) {
	mux.Handle(derivationqueue.TypeSingle, tasks.SingleHandler{Pipeline: single, Events: events, Publisher: publisher})
	mux.Handle(derivationqueue.TypeCollection, tasks.CollectionHandler{Pipeline: collection, Events: events, Publisher: publisher, MaxBatchSize: cfg.MaxBatchSize})
	mux.Handle(derivationqueue.TypeActive, tasks.ActiveHandler{Pipeline: collection, Events: events, Publisher: publisher})
	mux.Handle(calculatorqueue.TypeDerivationSourceSaved, tasks.SourcePriceSavedHandler{Pipeline: collection, Events: events, Publisher: publisher})
	mux.Handle(calculatorqueue.TypeDerivationSourcesSaved, tasks.SourcePricesSavedHandler{Pipeline: collection, Events: events, Publisher: publisher})
}
func registerRunRoutes(router chi.Router, single commands.SingleRuns, collection commands.CollectionRuns, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	derivationruns.RegisterRoutes(router, derivationruns.Single{Service: single}, derivationruns.Collection{Service: collection, MaxBodyBytes: httpCfg.MaxBodyBytes}, []byte(authCfg.Key), authCfg.PricingScope, httpCfg.RequestTimeout)
}
