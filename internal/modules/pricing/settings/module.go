// Package settings composes pricing configuration services and adapters.
package settings

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/commands"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/httpapi"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/infra/postgres"
	groupstore "github.com/PapilioVPN/price-api/internal/modules/sources/groups/infra/postgres"
	appsettings "github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

var Module = fx.Module("pricing-settings",
	fx.Provide(newRepository, newAssetRepository, newAssetSingle, newAssetCollection, newEngineChanges, newAssetChanges, fx.Private),
	fx.Provide(newSingle),
	fx.Invoke(registerRoutes),
)

func newRepository(pool *pgxpool.Pool) postgres.Repository { return postgres.Repository{DB: pool} }
func newAssetRepository(pool *pgxpool.Pool) postgres.AssetRepository {
	return postgres.AssetRepository{DB: pool}
}
func newSingle(repository postgres.Repository) services.Single {
	return services.Single{Repository: repository}
}
func newAssetSingle(repository postgres.AssetRepository, groups groupstore.Repository) services.AssetSingle {
	return services.AssetSingle{Repository: repository, Groups: groups}
}
func newAssetCollection(repository postgres.AssetRepository) services.AssetCollection {
	return services.AssetCollection{Repository: repository}
}

func newEngineChanges(single services.Single, schedule commands.EngineScheduler) commands.Engine {
	return commands.Engine{Settings: single, Schedule: schedule}
}

type assetChangeParams struct {
	fx.In
	Settings       services.AssetSingle
	Schedule       commands.AssetScheduler
	Configurations cache.Forgetter `name:"calculator_configuration" optional:"true"`
}

func newAssetChanges(p assetChangeParams) commands.Asset {
	return commands.Asset{Settings: p.Settings, Schedule: p.Schedule, Configurations: p.Configurations}
}

func registerRoutes(router chi.Router, single services.Single, assets services.AssetSingle, collection services.AssetCollection, engineChanges commands.Engine, assetChanges commands.Asset, httpCfg appsettings.HTTPConfig, authCfg appsettings.AuthConfig) {
	httpapi.RegisterRoutes(router, httpapi.Single{Service: single, Changes: engineChanges, MaxBodyBytes: httpCfg.MaxBodyBytes},
		httpapi.AssetSingle{Service: assets, Changes: assetChanges, MaxBodyBytes: httpCfg.MaxBodyBytes, MaxGroups: httpCfg.MaxBatchSize},
		httpapi.AssetCollection{Service: collection, MaxBatchSize: httpCfg.MaxBatchSize},
		[]byte(authCfg.Key), authCfg.PricingScope, httpCfg.RequestTimeout)
}
