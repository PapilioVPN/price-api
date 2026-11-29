// Package health composes dependency health services and adapters.
package health

import (
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/system/health/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/system/health/httpapi"
	healthpg "github.com/PapilioVPN/price-api/internal/modules/system/health/infra/postgres"
	healthredis "github.com/PapilioVPN/price-api/internal/modules/system/health/infra/redis"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/settings"
)

// Module uses the process-owned PostgreSQL and Redis clients.
var Module = fx.Module("health",
	fx.Provide(newService, fx.Private),
	fx.Invoke(registerRoutes),
)

func newService(pool *pgxpool.Pool, cache *redis.Client) services.Service {
	return services.Service{Postgres: healthpg.Probe{Pool: pool}, Redis: healthredis.Probe{Client: cache}}
}

func registerRoutes(router chi.Router, service services.Service, healthCfg settings.HealthConfig, authCfg settings.AuthConfig) {
	handler := httpapi.Handler{Service: service, Timeout: healthCfg.Timeout}
	router.Get("/health", handler.Public)
	router.With(auth.Require([]byte(authCfg.Key), "system", auth.Read)).Mount("/admin/health", handler.Admin())
}
