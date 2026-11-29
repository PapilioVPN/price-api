// Package groups composes the source group services and adapters.
package groups

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/sources/groups/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/groups/httpapi"
	"github.com/PapilioVPN/price-api/internal/modules/sources/groups/infra/postgres"
	providerstore "github.com/PapilioVPN/price-api/internal/modules/sources/providers/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

// Module owns group construction and registration using shared process resources.
var Module = fx.Module("source-groups",
	fx.Provide(newRepository),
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
	Providers      providerstore.Repository
}

func newSingle(p writeParams) services.Single {
	return services.Single{Repository: p.Repository, Configurations: cache.Forgetters{p.Configurations, p.Calculator}, Providers: p.Providers}
}

func newCollection(repository postgres.Repository) services.Collection {
	return services.Collection{Repository: repository}
}

func registerRoutes(router chi.Router, single services.Single, collection services.Collection, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	router.Mount("/admin/source-groups", httpapi.Routes(
		httpapi.Single{Service: single, MaxBodyBytes: httpCfg.MaxBodyBytes},
		httpapi.Collection{
			Service: collection, DefaultPerPage: httpCfg.DefaultLimit,
			MaxPerPage: httpCfg.MaxLimit, MaxBatchSize: httpCfg.MaxBatchSize,
		},
		[]byte(authCfg.Key), authCfg.PricingScope, httpCfg.RequestTimeout,
	))
}
