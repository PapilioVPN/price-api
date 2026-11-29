// Package bubbles composes the catalog bubble services and adapters.
package bubbles

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/httpapi"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/settings"
)

// Module owns bubble construction and registration using shared process resources.
var Module = fx.Module("bubbles",
	fx.Provide(newRepository),
	fx.Provide(newSingle, newCollection, fx.Private),
	fx.Invoke(registerRoutes),
)

func newRepository(pool *pgxpool.Pool) postgres.Repository {
	return postgres.Repository{DB: pool}
}

func newSingle(repository postgres.Repository) services.Single {
	return services.Single{Repository: repository}
}

func newCollection(repository postgres.Repository) services.Collection {
	return services.Collection{Repository: repository}
}

func registerRoutes(router chi.Router, single services.Single, collection services.Collection, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	router.Mount("/admin/bubbles", httpapi.Routes(
		httpapi.Single{Service: single, MaxBodyBytes: httpCfg.MaxBodyBytes},
		httpapi.Collection{
			Service: collection, DefaultPerPage: httpCfg.DefaultLimit,
			MaxPerPage: httpCfg.MaxLimit, MaxBatchSize: httpCfg.MaxBatchSize,
		},
		[]byte(authCfg.Key), authCfg.PricingScope, httpCfg.RequestTimeout,
	))
}
