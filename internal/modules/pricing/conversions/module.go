// Package conversions composes per-symbol conversion management and adapters.
package conversions

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/httpapi"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

var Module = fx.Module("pricing-conversions",
	fx.Provide(newRepository, newSingle, newCollection, fx.Private),
	fx.Invoke(registerRoutes),
)

func newRepository(pool *pgxpool.Pool) postgres.Repository { return postgres.Repository{DB: pool} }

type writeParams struct {
	fx.In
	Repository     postgres.Repository
	Configurations cache.Forgetter `name:"calculator_configuration" optional:"true"`
}

func newSingle(p writeParams) services.Single {
	return services.Single{Repository: p.Repository, Configurations: p.Configurations}
}
func newCollection(repository postgres.Repository) services.Collection {
	return services.Collection{Repository: repository}
}

func registerRoutes(router chi.Router, single services.Single, collection services.Collection, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	httpapi.RegisterRoutes(router, httpapi.Single{Service: single, MaxBodyBytes: httpCfg.MaxBodyBytes},
		httpapi.Collection{Service: collection, MaxBatchSize: httpCfg.MaxBatchSize},
		[]byte(authCfg.Key), authCfg.PricingScope, httpCfg.RequestTimeout)
}
