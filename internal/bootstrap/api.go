package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/hibiken/asynq"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/catalog"
	"github.com/PapilioVPN/price-api/internal/modules/pricing"
	"github.com/PapilioVPN/price-api/internal/modules/sources"
	"github.com/PapilioVPN/price-api/internal/modules/system"
	"github.com/PapilioVPN/price-api/internal/platform/httpserver"
	"github.com/PapilioVPN/price-api/internal/platform/postgres"
	"github.com/PapilioVPN/price-api/internal/platform/redis"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func Run(ctx context.Context, cfg settings.Config) (err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := cfg.Validate(); err != nil {
		return err
	}
	pool, err := postgres.Open(ctx, cfg.Postgres.URL, cfg.Postgres.MaxConnections)
	if err != nil {
		return err
	}
	defer pool.Close()
	cache, err := redis.Open(cfg.Redis.URL)
	if err != nil {
		return err
	}
	defer cache.Close()
	queueRedis, err := redis.Open(cfg.Jobs.RedisURL)
	if err != nil {
		return err
	}
	defer queueRedis.Close()
	if err := queueRedis.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("jobs redis is unavailable: %w", err)
	}
	queue := asynq.NewClientFromRedisClient(queueRedis)
	defer queue.Close()
	mux := asynq.NewServeMux()
	workers := asynq.NewServerFromRedisClient(queueRedis, asynq.Config{
		Concurrency: cfg.Jobs.Concurrency, Queues: cfg.Jobs.Queues,
		ShutdownTimeout: cfg.Jobs.ShutdownTimeout, TaskCheckInterval: cfg.Jobs.TaskCheckInterval,
	})
	transport := http.DefaultTransport.(*http.Transport).Clone()
	client := &http.Client{Transport: transport}
	defer client.CloseIdleConnections()

	var router chi.Router
	app := fx.New(
		fx.NopLogger, // The process entry point reports startup and shutdown errors.
		fx.Supply(pool, cache, queue, mux, workers, client, cfg.HTTP, cfg.Auth, cfg.Health, cfg.Jobs, cfg.Logins, cfg.Engine, cfg.Calculator, cfg.Bubbles, cfg.Charts, cfg.Bridge, cfg.WebSocket),
		fx.Supply(fx.Annotate(queueRedis, fx.ResultTags(`name:"jobs"`))),
		fx.Provide(newRouter),
		catalog.Module,
		pricing.Module,
		sources.Module,
		system.Module,
		fx.Invoke(startWorkers),
		fx.Populate(&router),
	)
	if err := app.Start(ctx); err != nil {
		return err
	}
	go func() {
		select {
		case <-app.Done():
			cancel()
		case <-ctx.Done():
		}
	}()
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.HTTP.ShutdownTimeout)
		defer cancel()
		err = errors.Join(err, app.Stop(shutdownCtx))
	}()

	server := &http.Server{
		Addr: cfg.HTTP.Address, Handler: router, ReadHeaderTimeout: cfg.HTTP.ReadTimeout,
		ReadTimeout: cfg.HTTP.ReadTimeout, WriteTimeout: cfg.HTTP.WriteTimeout, IdleTimeout: cfg.HTTP.IdleTimeout,
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	listener, err := net.Listen("tcp", cfg.HTTP.Address)
	if err != nil {
		return err
	}
	return httpserver.Serve(ctx, server, listener, cfg.HTTP.ShutdownTimeout)
}

func newRouter() chi.Router {
	router := chi.NewRouter()
	router.Use(middleware.RequestID, httpserver.Recoverer)
	router.NotFound(func(w http.ResponseWriter, r *http.Request) {
		httpresponse.Error(w, http.StatusNotFound, httpresponse.RouteNotFound, "Not found")
	})
	router.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		httpresponse.Error(w, http.StatusMethodNotAllowed, httpresponse.MethodNotAllowed, "Method not allowed")
	})
	return router
}
