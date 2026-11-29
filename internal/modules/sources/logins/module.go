// Package logins composes provider login configuration management.
package logins

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/commands"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/execution"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/recovery"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/services"
	loginconfigurations "github.com/PapilioVPN/price-api/internal/modules/sources/logins/httpapi/configurations"
	loginruns "github.com/PapilioVPN/price-api/internal/modules/sources/logins/httpapi/runs"
	loginqueue "github.com/PapilioVPN/price-api/internal/modules/sources/logins/infra/asynq"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/infra/httpgateway"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/tasks"
	providerservices "github.com/PapilioVPN/price-api/internal/modules/sources/providers/app/services"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

var Module = fx.Module("logins",
	fx.Provide(newRepository, newSingle, newCollection, newExecutor, newPipeline, newQueue, newMatcher, newRuns, fx.Private),
	fx.Provide(newRecoverySingle, newRecoveryCollection),
	fx.Invoke(registerRoutes, registerTasks, registerRunRoutes),
)

func newRepository(pool *pgxpool.Pool) postgres.Repository { return postgres.Repository{DB: pool} }

type writeParams struct {
	fx.In
	Repository     postgres.Repository
	Configurations cache.Forgetter `name:"engine_configuration" optional:"true"`
}

func newSingle(p writeParams) services.Single {
	return services.Single{Repository: p.Repository, Configurations: p.Configurations}
}
func newCollection(repository postgres.Repository) services.Collection {
	return services.Collection{Repository: repository}
}

func newExecutor(client *http.Client, cfg settings.LoginConfig) *execution.Executor {
	return &execution.Executor{Gateway: httpgateway.Client{HTTP: client, MaxResponseBytes: cfg.MaxResponseBytes}}
}

func newPipeline(configuration services.Single, executor *execution.Executor, credentials providerservices.Credentials) pipelines.Single {
	return pipelines.Single{Configurations: configuration, Login: executor, Credentials: credentials}
}

func newQueue(queue *asynq.Client, cfg settings.LoginConfig) loginqueue.Client {
	return loginqueue.Client{Queue: queue, QueueName: cfg.Queue, Timeout: cfg.Timeout, Retention: cfg.Retention, MaxRetry: cfg.MaxRetry}
}

func newRuns(configuration services.Single, queue loginqueue.Client) commands.Runs {
	return commands.Runs{Configurations: configuration, Queue: queue}
}

func newMatcher() *execution.AutoLoginMatcher { return &execution.AutoLoginMatcher{} }
func newRecoverySingle(matcher *execution.AutoLoginMatcher, queue loginqueue.Client) recovery.Single {
	return recovery.Single{Matcher: matcher, Queue: queue}
}
func newRecoveryCollection(matcher *execution.AutoLoginMatcher, queue loginqueue.Client) recovery.Collection {
	return recovery.Collection{Matcher: matcher, Queue: queue}
}

func registerTasks(mux *asynq.ServeMux, pipeline pipelines.Single, queue loginqueue.Client) {
	mux.Handle(loginqueue.TypeRun, tasks.Handler{Pipeline: pipeline, Events: queue})
	mux.Handle(loginqueue.TypeAutomatic, tasks.AutomaticHandler{Pipeline: pipeline, Events: queue})
}

func registerRunRoutes(router chi.Router, runs commands.Runs, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	loginruns.RegisterRoutes(router, loginruns.Handler{Service: runs}, []byte(authCfg.Key), authCfg.PricingScope, httpCfg.RequestTimeout)
}

func registerRoutes(router chi.Router, single services.Single, collection services.Collection, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	loginconfigurations.RegisterRoutes(router,
		loginconfigurations.Single{Service: single, MaxBodyBytes: httpCfg.MaxBodyBytes},
		loginconfigurations.Collection{Service: collection, MaxBatchSize: httpCfg.MaxBatchSize},
		[]byte(authCfg.Key), authCfg.PricingScope, httpCfg.RequestTimeout)
}
