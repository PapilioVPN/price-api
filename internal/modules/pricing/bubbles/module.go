// Package bubbles composes reference settings, valuation pipelines and queued execution.
package bubbles

import (
	"github.com/go-chi/chi/v5"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.uber.org/fx"

	assetstore "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/infra/postgres"
	bubblestore "github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/infra/postgres"
	symbolstore "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/calculation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/commands"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/services"
	bubbleprices "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/httpapi/prices"
	bubbleruns "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/httpapi/runs"
	bubblesettings "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/httpapi/settings"
	bubblequeue "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/asynq"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/postgres"
	valuationstore "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/tasks"
	assetcalculation "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/calculation"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/redis"
	groupstore "github.com/PapilioVPN/price-api/internal/modules/sources/groups/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/settings"
)

var Module = fx.Module("pricing-bubbles",
	fx.Provide(newCalculation, newRepository, newSingle, newCollection, newConfigurations, newStore, newPrices, newQuotes,
		newSinglePipeline, newCollectionPipeline, newQueue, newSingleRuns, newCollectionRuns, fx.Private),
	fx.Invoke(registerRoutes, registerTasks, registerRunRoutes, registerPriceRoutes),
)

func newRepository(pool *pgxpool.Pool) postgres.Repository { return postgres.Repository{DB: pool} }

func newSingle(repository postgres.Repository, bubbles bubblestore.Repository, assets assetstore.Repository,
	symbols symbolstore.Repository, groups groupstore.Repository) services.Single {
	return services.Single{Repository: repository, Bubbles: bubbles, Assets: assets, Symbols: symbols, Groups: groups}
}

func newConfigurations(pool *pgxpool.Pool) postgres.Configurations {
	return postgres.Configurations{DB: pool}
}
func newStore(client *redis.Client) valuationstore.Repository {
	return valuationstore.Repository{Client: client}
}
func newPrices(client *redis.Client) pricestore.Repository {
	return pricestore.Repository{Client: client}
}
func newQuotes(client *redis.Client) enginestore.Repository {
	return enginestore.Repository{Client: client}
}

func newSinglePipeline(configurations postgres.Configurations, quotes enginestore.Repository, prices pricestore.Repository, store valuationstore.Repository, calculator calculation.Calculator) pipelines.Single {
	return pipelines.Single{Calculator: calculator, Configurations: configurations, Quotes: quotes, Prices: prices, Store: store}
}
func newCollectionPipeline(configurations postgres.Configurations, quotes enginestore.Repository, prices pricestore.Repository, store valuationstore.Repository, calculator calculation.Calculator) pipelines.Collection {
	return pipelines.Collection{Calculator: calculator, Configurations: configurations, Quotes: quotes, Prices: prices, Store: store}
}
func newQueue(client *asynq.Client, cfg settings.BubblesConfig) bubblequeue.Client {
	return bubblequeue.Client{Queue: client, QueueName: cfg.Queue, Timeout: cfg.Timeout, Retention: cfg.Retention, MaxRetry: cfg.MaxRetry}
}
func newSingleRuns(queue bubblequeue.Client) commands.SingleRuns {
	return commands.SingleRuns{Queue: queue}
}
func newCollectionRuns(queue bubblequeue.Client, cfg settings.HTTPConfig) commands.CollectionRuns {
	return commands.CollectionRuns{Queue: queue, MaxBatchSize: cfg.MaxBatchSize}
}
func registerTasks(mux *asynq.ServeMux, single pipelines.Single, collection pipelines.Collection, cfg settings.HTTPConfig, queue bubblequeue.Client) {
	mux.Handle(bubblequeue.TypeSingle, tasks.SingleHandler{Pipeline: single})
	mux.Handle(bubblequeue.TypeCollection, tasks.CollectionHandler{Pipeline: collection, MaxBatchSize: cfg.MaxBatchSize})
	mux.Handle(bubblequeue.TypeActive, tasks.ActiveHandler{Pipeline: collection})
	mux.Handle(calculatorqueue.TypePriceSaved, tasks.PriceSavedHandler{Queue: queue})
	mux.Handle(calculatorqueue.TypePricesSaved, tasks.PricesSavedHandler{Queue: queue})
	mux.Handle(bubblequeue.TypeAutomaticSingle, tasks.AutomaticSingleHandler{Pipeline: single})
	mux.Handle(bubblequeue.TypeAutomaticCollection, tasks.AutomaticCollectionHandler{Pipeline: collection})
}
func registerRunRoutes(router chi.Router, single commands.SingleRuns, collection commands.CollectionRuns, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	bubbleruns.RegisterRoutes(router, bubbleruns.Single{Service: single}, bubbleruns.Collection{Service: collection, MaxBodyBytes: httpCfg.MaxBodyBytes},
		[]byte(authCfg.Key), authCfg.PricingScope, httpCfg.RequestTimeout)
}

func newCollection(repository postgres.Repository) services.Collection {
	return services.Collection{Repository: repository}
}

func registerRoutes(router chi.Router, single services.Single, collection services.Collection, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	bubblesettings.RegisterRoutes(router,
		bubblesettings.Single{Service: single, MaxBodyBytes: httpCfg.MaxBodyBytes, MaxBatchSize: httpCfg.MaxBatchSize},
		bubblesettings.Collection{Service: collection, MaxBatchSize: httpCfg.MaxBatchSize},
		[]byte(authCfg.Key), authCfg.PricingScope, httpCfg.RequestTimeout)
}

func registerPriceRoutes(router chi.Router, store valuationstore.Repository, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	bubbleprices.RegisterRoutes(router, bubbleprices.Single{Store: store}, bubbleprices.Collection{Store: store, MaxBatchSize: httpCfg.MaxBatchSize}, []byte(authCfg.Key), authCfg.PricingScope, httpCfg.RequestTimeout)
}

func newCalculation() calculation.Calculator {
	return calculation.Calculator{Assets: new(assetcalculation.Calculator)}
}
