// Package assets composes the catalog asset services and adapters.
package assets

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/app/queries"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/httpapi"
	publiccatalog "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/httpapi/public"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

// Module owns asset construction and registration using shared process resources.
var Module = fx.Module("assets",
	fx.Provide(newRepository, newCatalog),
	fx.Provide(newSingle, newCollection, fx.Private),
	fx.Invoke(registerRoutes),
)

func newRepository(pool *pgxpool.Pool) postgres.Repository {
	return postgres.Repository{DB: pool}
}

type writeParams struct {
	fx.In
	Repository     postgres.Repository
	Configurations cache.Forgetter `name:"engine_configuration" optional:"true"`
	Calculator     cache.Forgetter `name:"calculator_configuration" optional:"true"`
}

func newSingle(p writeParams) services.Single {
	return services.Single{Repository: p.Repository, Configurations: cache.Forgetters{p.Configurations, p.Calculator}}
}

func newCollection(repository postgres.Repository) services.Collection {
	return services.Collection{Repository: repository}
}

func registerRoutes(router chi.Router, single services.Single, collection services.Collection, catalog queries.Catalog, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	publiccatalog.RegisterRoutes(router, publiccatalog.Handler{Query: catalog}, httpCfg.RequestTimeout)
	router.Mount("/admin/assets", httpapi.Routes(
		httpapi.Single{Service: single, MaxBodyBytes: httpCfg.MaxBodyBytes},
		httpapi.Collection{
			Service: collection, DefaultPerPage: httpCfg.DefaultLimit,
			MaxPerPage: httpCfg.MaxLimit, MaxBatchSize: httpCfg.MaxBatchSize,
		},
		[]byte(authCfg.Key), authCfg.PricingScope, httpCfg.RequestTimeout,
	))
}

func newCatalog(repository postgres.Repository) queries.Catalog {
	return queries.Catalog{Repository: repository}
}
