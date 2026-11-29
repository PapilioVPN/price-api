//go:build integration

package integration_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/redis/go-redis/v9"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/system/jobs"
	platformredis "github.com/PapilioVPN/price-api/internal/platform/redis"
	"github.com/PapilioVPN/price-api/internal/settings"
)

func TestMonitorLifecycleClosesConnectionsOnStopAndStartupRollback(t *testing.T) {
	redisURL := os.Getenv("TEST_PRICE_JOBS_URL")
	shared, err := platformredis.Open(redisURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = shared.Close() })
	for _, test := range []struct {
		name  string
		abort bool
	}{{"normal shutdown", false}, {"startup rollback", true}} {
		t.Run(test.name, func(t *testing.T) {
			key := "monitor-module-lifecycle-signing-key"
			token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
				"sub": "1", "aud": "admin", "type": "access", "jti": "monitor-lifecycle",
				"iat": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(time.Minute).Unix(),
				"data": map[string]any{"scopes": map[string]int{"system": 1}},
			}).SignedString([]byte(key))
			if err != nil {
				t.Fatal(err)
			}
			router := chi.NewRouter()
			readQueues := func() *httptest.ResponseRecorder {
				request := httptest.NewRequest(http.MethodGet, "/admin/jobs/api/queues", nil)
				request.Header.Set("Authorization", "Bearer "+token)
				response := httptest.NewRecorder()
				router.ServeHTTP(response, request)
				return response
			}
			startupFailure := errors.New("controlled startup failure after monitor start")
			options := []fx.Option{
				fx.NopLogger,
				fx.Supply(settings.JobsConfig{RedisURL: redisURL}, settings.AuthConfig{Key: key}),
				fx.Provide(func() chi.Router { return router }),
				jobs.Module,
			}
			if test.abort {
				options = append(options, fx.Invoke(func(lifecycle fx.Lifecycle) {
					lifecycle.Append(fx.Hook{OnStart: func(context.Context) error {
						if response := readQueues(); response.Code != http.StatusOK {
							return errors.New("monitor was not ready before the controlled failure")
						}
						return startupFailure
					}})
				}))
			}
			app := fx.New(options...)
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				if err := app.Stop(ctx); err != nil {
					t.Errorf("monitor cleanup: %v", err)
				}
			})
			err = app.Start(t.Context())
			if test.abort {
				if !errors.Is(err, startupFailure) {
					t.Fatalf("startup did not preserve its failure: %v", err)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				if response := readQueues(); response.Code != http.StatusOK {
					t.Fatalf("started monitor: %d %s", response.Code, response.Body.String())
				}
				if err := app.Stop(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			// The real SDK handler exposes the closed connection after its owner stops.
			response := readQueues()
			if response.Code != http.StatusInternalServerError || !strings.Contains(response.Body.String(), redis.ErrClosed.Error()) {
				t.Fatalf("monitor retained its connections: %d %s", response.Code, response.Body.String())
			}
			if err := shared.Ping(t.Context()).Err(); err != nil {
				t.Fatalf("monitor shutdown affected another Redis client: %v", err)
			}
		})
	}
}
