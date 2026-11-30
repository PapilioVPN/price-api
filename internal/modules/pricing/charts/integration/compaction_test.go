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
	"github.com/hibiken/asynq"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	redisstore "github.com/PapilioVPN/price-api/internal/platform/redis"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestNativeChartCompactionManualAndScheduled(t *testing.T) {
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
			cfg := settings.ChartsConfig{BatchSize: 100, MaxReadCandles: 600000, Interval: time.Minute, FlushInterval: time.Hour, Queue: queueCfg.Queue, Timeout: 5 * time.Second, Retention: time.Hour,
				History: settings.ChartHistoryConfig{MinuteKeep: 30 * 24 * time.Hour, HourKeep: 365 * 24 * time.Hour, CompactionInterval: time.Second}}
			if manual {
				cfg.History.CompactionInterval = time.Hour
			}
			var router chi.Router
			app := fx.New(fx.NopLogger, fx.Supply(pool, cache, queue, mux, cfg, fx.Annotate(jobs, fx.ResultTags(`name:"jobs"`)),
				settings.HTTPConfig{RequestTimeout: time.Second}, settings.AuthConfig{Key: "chart-compaction-test-key", PricingScope: "pricing"}),
				fx.Provide(func() chi.Router { return chi.NewRouter() }), charts.Module, fx.Populate(&router))
			if err := app.Start(ctx); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := app.Stop(context.Background()); err != nil {
					t.Error(err)
				}
			})
			old := time.Now().UTC().Add(-40 * 24 * time.Hour).Truncate(time.Hour).UnixMilli()
			store := postgres.Repository{DB: pool}
			c := domain.Candle{Timestamp: old, IntervalSeconds: 60, Open: 9007199254740993, High: 9007199254740995, Low: 9007199254740991, Close: 9007199254740994, FirstSampleAt: old + 1, LastSampleAt: old + 59000}
			if err := store.SaveAsset(ctx, domain.AssetCandle{AssetID: 1, Candle: c}); err != nil {
				t.Fatal(err)
			}
			if err := store.SaveSource(ctx, domain.SourceCandle{ProviderID: 1, SymbolID: 2, Candle: c}); err != nil {
				t.Fatal(err)
			}
			var taskID string
			if manual {
				for _, mask := range []uint64{0, auth.Read, auth.Create} {
					request := httptest.NewRequest("POST", "/admin/pricing/charts/compactions", nil)
					if mask != 0 {
						token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "1", "aud": "admin", "type": "access", "jti": "chart-compaction", "iat": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(time.Minute).Unix(), "data": map[string]any{"scopes": map[string]uint64{"pricing": mask}}}).SignedString([]byte("chart-compaction-test-key"))
						if err != nil {
							t.Fatal(err)
						}
						request.Header.Set("Authorization", "Bearer "+token)
					}
					counter.Count.Store(0)
					response := httptest.NewRecorder()
					router.ServeHTTP(response, request)
					want := 401
					if mask == auth.Read {
						want = 403
					}
					if mask == auth.Create {
						want = 202
					}
					if response.Code != want || counter.Count.Load() != 0 {
						t.Fatal("submission permissions/SQL", response.Code, response.Body.String(), counter.Count.Load())
					}
					if mask == auth.Create {
						var receipt struct {
							Data struct {
								TaskID string `json:"task_id"`
							} `json:"data"`
						}
						if err := json.Unmarshal(response.Body.Bytes(), &receipt); err != nil || receipt.Data.TaskID == "" {
							t.Fatal("missing native receipt", err)
						}
						taskID = receipt.Data.TaskID
					}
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
				rows, err := store.GetAssetRange(ctx, 1, 3600, old, old+3600000)
				if err != nil {
					t.Fatal(err)
				}
				source, err := store.GetSourceRange(ctx, 1, 2, 3600, old, old+3600000)
				if err != nil {
					t.Fatal(err)
				}
				complete := len(rows) == 1 && len(source) == 1
				if complete && manual {
					info, err := inspector.GetTaskInfo(cfg.Queue, taskID)
					if err != nil {
						t.Fatal(err)
					}
					complete = info.State == asynq.TaskStateCompleted
					if complete {
						var result services.CompactionResult
						if err := json.Unmarshal(info.Result, &result); err != nil || result.AssetHours.Rows != 1 || result.SourceHours.Rows != 1 {
							t.Fatal("worker result", result, err)
						}
					}
				}
				if complete {
					if rows[0].Close != c.Close || source[0].High != c.High {
						t.Fatal("compaction changed exact prices", rows, source)
					}
					originals, err := store.GetAssetRange(ctx, 1, 60, old, old+3600000)
					if err != nil || len(originals) != 0 {
						t.Fatal("duplicate history remained", originals, err)
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("native compaction did not complete")
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
	}
}
