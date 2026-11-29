// Package providers composes quote provider storage and adapters.
package providers

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/app/services"
	providercredentials "github.com/PapilioVPN/price-api/internal/modules/sources/providers/httpapi/credentials"
	providerdefinitions "github.com/PapilioVPN/price-api/internal/modules/sources/providers/httpapi/definitions"
	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

// Module owns provider construction and exposes storage for reference reads.
var Module = fx.Module("providers",
	fx.Provide(newRepository, newCredentials),
	fx.Provide(newSingle, newCollection, newCredentialCollection, fx.Private),
	fx.Invoke(registerRoutes, registerCredentialsRoutes),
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

func newCredentials(p writeParams) services.Credentials {
	return services.Credentials{Repository: p.Repository, Configurations: p.Configurations}
}

func newCredentialCollection(repository postgres.Repository) services.CredentialCollection {
	return services.CredentialCollection{Repository: repository}
}

func registerCredentialsRoutes(router chi.Router, single services.Credentials, collection services.CredentialCollection, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	providercredentials.RegisterRoutes(router,
		providercredentials.Single{Service: single, MaxBodyBytes: httpCfg.MaxBodyBytes},
		providercredentials.Collection{Service: collection, MaxBatchSize: httpCfg.MaxBatchSize},
		[]byte(authCfg.Key), authCfg.PricingScope, httpCfg.RequestTimeout)
}

func registerRoutes(router chi.Router, single services.Single, collection services.Collection, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	providerdefinitions.RegisterRoutes(router,
		providerdefinitions.Single{Service: single, MaxBodyBytes: httpCfg.MaxBodyBytes},
		providerdefinitions.Collection{Service: collection, DefaultPerPage: httpCfg.DefaultLimit,
			MaxPerPage: httpCfg.MaxLimit, MaxBatchSize: httpCfg.MaxBatchSize},
		[]byte(authCfg.Key), authCfg.PricingScope, httpCfg.RequestTimeout,
	)
}
