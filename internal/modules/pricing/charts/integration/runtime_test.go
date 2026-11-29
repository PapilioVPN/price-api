//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/postgres"
	chartredis "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/redis"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	redisstore "github.com/PapilioVPN/price-api/internal/platform/redis"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestChartNativeManualAndScheduledPersistence(t *testing.T) {
	for _, manual := range []bool{true, false} {
		t.Run(map[bool]string{true: "manual", false: "scheduled"}[manual], func(t *testing.T) {
			ctx, pool, counter := testutil.Postgres(t)
			_, cache, _ := testutil.Redis(t)
			queue, mux, queueCfg, _ := testutil.Jobs(t)
			jobs, err := redisstore.Open(os.Getenv("TEST_PRICE_JOBS_URL"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = jobs.Close() })
			cfg := settings.ChartsConfig{MaxReadCandles: 100000, BatchSize: 100, Interval: time.Minute, FlushInterval: time.Second, Queue: queueCfg.Queue, Timeout: time.Second, Retention: time.Hour}
			cfg.History = settings.ChartHistoryConfig{MinuteKeep: 30 * 24 * time.Hour, HourKeep: 365 * 24 * time.Hour, CompactionInterval: time.Hour}
			if manual {
				cfg.FlushInterval = time.Hour
			}
			var buffer *chartredis.Buffer
			key := "test-chart-runtime-" + uuid.NewString()
			t.Cleanup(func() { _ = cache.Del(context.Background(), key).Err() })
			var router chi.Router
			app := fx.New(fx.NopLogger, fx.Supply(pool, cache, queue, mux, cfg,
				fx.Annotate(jobs, fx.ResultTags(`name:"jobs"`)), settings.HTTPConfig{RequestTimeout: time.Second}, settings.AuthConfig{Key: "chart-test-signing-key", PricingScope: "chart-test"}),
				fx.Provide(func() chi.Router { return chi.NewRouter() }), charts.Module, fx.Populate(&router, &buffer))
			if err := app.Start(ctx); err != nil {
				t.Fatal(err)
			}
			buffer.Key = key
			t.Cleanup(func() {
				if err := app.Stop(context.Background()); err != nil {
					t.Error(err)
				}
			})
			start := time.Now().UTC().Truncate(time.Minute).Add(-time.Minute).UnixMilli()
			prepared, err := chartredis.Prepare([]domain.Observation{{ID: "sample", AssetID: 1, Timestamp: start + 1000, Price: 9007199254740993}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := cache.TxPipelined(ctx, func(p redis.Pipeliner) error { buffer.Queue(ctx, p, prepared); return nil }); err != nil {
				t.Fatal(err)
			}
			counter.Count.Store(0)
			var taskID string
			if manual {
				unsigned := httptest.NewRecorder()
				router.ServeHTTP(unsigned, httptest.NewRequest("POST", "/admin/pricing/charts/runs", nil))
				if unsigned.Code != 401 {
					t.Fatal("manual endpoint is not protected", unsigned.Code)
				}
				claims := jwt.MapClaims{"sub": "1", "aud": "admin", "type": "access", "jti": "chart-test", "iat": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(time.Hour).Unix(), "data": map[string]any{"scopes": map[string]uint64{"chart-test": auth.Create}}}
				token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("chart-test-signing-key"))
				if err != nil {
					t.Fatal(err)
				}
				request := httptest.NewRequest("POST", "/admin/pricing/charts/runs", nil)
				request.Header.Set("Authorization", "Bearer "+token)
				response := httptest.NewRecorder()
				router.ServeHTTP(response, request)
				var receipt struct {
					Data struct {
						TaskID string `json:"task_id"`
					} `json:"data"`
				}
				if response.Code != 202 || json.Unmarshal(response.Body.Bytes(), &receipt) != nil || receipt.Data.TaskID == "" {
					t.Fatal("manual submission", response.Code, response.Body.String())
				}
				taskID = receipt.Data.TaskID
				if counter.Count.Load() != 0 {
					t.Fatal("manual request touched SQL")
				}
			}
			worker := asynq.NewServerFromRedisClient(jobs, asynq.Config{Concurrency: 1, Queues: map[string]int{cfg.Queue: 1}, TaskCheckInterval: 10 * time.Millisecond, ShutdownTimeout: time.Second})
			if err := worker.Start(mux); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(worker.Shutdown)
			inspector := asynq.NewInspectorFromRedisClient(jobs)
			defer inspector.Close()
			deadline := time.Now().Add(5 * time.Second)
			for {
				rows, err := (postgres.Repository{DB: pool}).GetAssetRange(ctx, 1, 60, start, start+60000)
				if err != nil {
					t.Fatal(err)
				}
				if len(rows) == 1 && cache.HLen(ctx, buffer.Key).Val() == 0 {
					if rows[0].Close != 9007199254740993 {
						t.Fatal("worker changed integer precision", rows)
					}
					if manual {
						info, err := inspector.GetTaskInfo(cfg.Queue, taskID)
						if err != nil || info.State != asynq.TaskStateCompleted {
							if time.Now().Before(deadline) {
								time.Sleep(10 * time.Millisecond)
								continue
							}
							t.Fatal("manual task did not complete", info, err)
						}
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("native scheduled/manual persistence did not execute")
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
	}
}
