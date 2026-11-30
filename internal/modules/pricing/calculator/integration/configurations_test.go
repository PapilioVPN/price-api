//go:build integration

package integration_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/hibiken/asynq"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/catalog"
	"github.com/PapilioVPN/price-api/internal/modules/pricing"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	calculatorpg "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/postgres"
	calculatorstore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/sources"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/settings"
)

// Add the real configuration management modules to the native calculator fixture.
func startManagement(t *testing.T, f *runtime) {
	t.Helper()
	if err := f.stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(t.Context(), "UPDATE asset_pricing_settings SET interval_ns=$1", int64(time.Hour)); err != nil {
		t.Fatal(err)
	}
	f.mux = asynq.NewServeMux()
	var router chi.Router
	app := fx.New(fx.NopLogger, fx.Supply(settings.BridgeConfig{}),
		fx.Supply(fx.Annotate(f.jobsRedis, fx.ResultTags(`name:"jobs"`))),
		fx.Supply(f.pool, f.prices.Client, f.queue, f.mux, f.config, &http.Client{},
			settings.EngineConfig{ConfigurationCacheTTL: time.Minute, Queue: f.config.Queue, Timeout: time.Second, Retention: time.Hour, MaxResponseBytes: 4096},
			settings.BubblesConfig{Queue: f.config.Queue, Timeout: time.Second, Retention: time.Hour},
			settings.ChartsConfig{History: settings.ChartHistoryConfig{MinuteKeep: 30 * 24 * time.Hour, HourKeep: 365 * 24 * time.Hour, CompactionInterval: time.Hour}, MaxReadCandles: 100000, BatchSize: 100, Interval: time.Minute, FlushInterval: time.Hour, Queue: f.config.Queue, Timeout: time.Second, Retention: time.Hour},
			settings.LoginConfig{Queue: f.config.Queue, Timeout: time.Second, Retention: time.Hour, MaxResponseBytes: 4096},
			settings.HTTPConfig{MaxBodyBytes: 4096, MaxBatchSize: 100, RequestTimeout: time.Second},
			settings.AuthConfig{Key: signingKey, PricingScope: pricingScope}),
		fx.Provide(func() chi.Router { return chi.NewRouter() }), catalog.Module, sources.Module, pricing.Module,
		fx.Decorate(func(store *calculatorstore.ConfigurationCache) *calculatorstore.ConfigurationCache {
			store.Key = f.prefix + ":calculator-configuration"
			return store
		}),
		fx.Decorate(func(store *enginestore.ConfigurationCache) *enginestore.ConfigurationCache {
			store.Key = f.prefix + ":engine-configuration"
			t.Cleanup(func() { _ = f.prices.Client.Del(context.Background(), store.Key).Err() })
			return store
		}), fx.Populate(&router, &f.schedule, &f.configurations))
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	f.router, f.stop = router, app.Stop
}

func configurationWrite(t *testing.T, f *runtime, method, path, body string, status int) {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+token(t, pricingScope, auth.Update|auth.Delete))
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
	}
}

func warmConfiguration(t *testing.T, f *runtime) *domain.Configuration {
	t.Helper()
	repo := calculatorpg.Repository{DB: f.pool}
	if _, err := (services.Collection{Repository: repo, Cache: f.configurations}).GetActive(t.Context()); err != nil {
		t.Fatal(err)
	}
	value, err := (services.Single{Repository: repo, Cache: f.configurations}).GetByAssetID(t.Context(), f.ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if size, err := f.prices.Client.HLen(t.Context(), f.configurations.Key).Result(); err != nil || size < 1 {
		t.Fatal("cache not warmed", err)
	}
	return value
}

func assertForgotten(t *testing.T, f *runtime) {
	t.Helper()
	if exists, err := f.prices.Client.Exists(t.Context(), f.configurations.Key).Result(); err != nil || exists != 0 {
		t.Fatal("committed change retained stale calculator configuration", err)
	}
	if f.pool.Stat().AcquiredConns() != 0 {
		t.Fatal("configuration operation retained SQL connection")
	}
}

func TestCalculatorConfigurationManagementInvalidatesEveryEligibilityDependency(t *testing.T) {
	f := newRuntime(t, 1)
	f.ctx = t.Context()
	startManagement(t, f)
	var groupID, providerID, fetcherID, extractorID, symbolID int64
	if err := f.pool.QueryRow(f.ctx, `SELECT g.id,p.id,f.id,e.id,s.id FROM symbols s
 JOIN extractors e ON e.symbol_id=s.id JOIN fetchers f ON f.id=e.fetcher_id
 JOIN providers p ON p.id=f.provider_id JOIN source_groups g ON g.id=p.group_id WHERE s.code=$1`, f.codes[0]+"-s").Scan(&groupID, &providerID, &fetcherID, &extractorID, &symbolID); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		path string
		id   int64
	}{
		{"source-groups", groupID}, {"providers", providerID}, {"fetchers", fetcherID}, {"extractors", extractorID}, {"symbols", symbolID}, {"assets", f.ids[0]},
	} {
		t.Run(item.path, func(t *testing.T) {
			warmConfiguration(t, f)
			path := fmt.Sprintf("/admin/%s/%d", item.path, item.id)
			configurationWrite(t, f, "PATCH", path, `{"is_active":false}`, 200)
			assertForgotten(t, f)
			current := warmConfiguration(t, f)
			if item.path == "assets" {
				if current != nil {
					t.Fatal("inactive asset remained cached")
				}
			} else if item.path == "symbols" {
				if len(current.Symbols) != 0 {
					t.Fatal("inactive symbol remained eligible")
				}
			} else if len(current.Symbols[0].Extractors) != 0 {
				t.Fatal("inactive source mapping remained eligible")
			}
			configurationWrite(t, f, "PATCH", path, `{"is_active":true}`, 200)
			assertForgotten(t, f)
			current = warmConfiguration(t, f)
			if current == nil || len(current.Symbols) != 1 || len(current.Symbols[0].Extractors) != 1 {
				t.Fatal("reactivated input not reloaded")
			}
		})
	}
	configurationWrite(t, f, "DELETE", fmt.Sprintf("/admin/assets/%d", f.ids[0]), "", 200)
	assertForgotten(t, f)
	if value := warmConfiguration(t, f); value != nil {
		t.Fatal("cascaded owner remained in cache")
	}
}

func TestCalculatorConfigurationConversionAndSettingsChangesReloadImmediately(t *testing.T) {
	f := newRuntime(t, 1)
	f.ctx = t.Context()
	startManagement(t, f)
	initial := warmConfiguration(t, f)
	var symbolID int64
	if err := f.pool.QueryRow(f.ctx, "SELECT id FROM symbols WHERE code=$1", initial.Symbols[0].Code).Scan(&symbolID); err != nil {
		t.Fatal(err)
	}
	conversionPath := fmt.Sprintf("/admin/symbols/%d/conversion", symbolID)
	body := fmt.Sprintf(`{"to_currency":"rial","multiplier":"2","divisor":"1","exchange_rate_code":%q,"rounding_increment":1}`, f.rateCode)
	configurationWrite(t, f, "PUT", conversionPath, body, 200)
	assertForgotten(t, f)
	if current := warmConfiguration(t, f); current.Symbols[0].Conversion.Multiplier != "2" {
		t.Fatal("old conversion remained cached")
	}
	configurationWrite(t, f, "DELETE", conversionPath, "", 200)
	assertForgotten(t, f)
	if current := warmConfiguration(t, f); current.Symbols[0].Conversion != nil {
		t.Fatal("removed conversion remained cached")
	}
	settingsPath := fmt.Sprintf("/admin/assets/%d/pricing-settings", f.ids[0])
	body = fmt.Sprintf(`{"is_active":false,"interval":"2h","aggregation":"median","group_priorities":[{"group_code":%q,"priority":9}]}`, f.prefix+"-g")
	configurationWrite(t, f, "PUT", settingsPath, body, 200)
	assertForgotten(t, f)
	current := warmConfiguration(t, f)
	if current.ScheduleEnabled || current.Aggregation != "median" || current.GroupPriorities[0].Priority != 9 {
		t.Fatal("saved pricing settings remained stale")
	}
	configurationWrite(t, f, "PUT", settingsPath, `{}`, 400)
	configurationWrite(t, f, "DELETE", "/admin/symbols/999999/conversion", "", 404)
	if f.prices.Client.Exists(f.ctx, f.configurations.Key).Val() != 1 {
		t.Fatal("rejected mutation forgot valid configuration")
	}
	configurationWrite(t, f, "DELETE", settingsPath, "", 200)
	assertForgotten(t, f)
	if current := warmConfiguration(t, f); current != nil {
		t.Fatal("removed pricing settings remained cached")
	}
}

func TestCalculatorHotConfigurationStillReadsLatestExchangeRate(t *testing.T) {
	f := newRuntime(t, 1)
	f.ctx = t.Context()
	worker := startWorker(t, f, f.mux, time.Second)
	first := accepted(t, request(t, f, path(f.ids[0]), "", auth.Create))
	await(t, f, first, asynq.TaskStateCompleted)
	rate, err := f.prices.GetPrice(f.ctx, f.rateCode)
	if err != nil {
		t.Fatal(err)
	}
	amount := int64(200000)
	rate.Amounts.Price = &amount
	if err := f.prices.Save(f.ctx, *rate); err != nil {
		t.Fatal(err)
	}
	f.queries.Count.Store(0)
	f.cacheCounter.Reset()
	second := accepted(t, request(t, f, path(f.ids[0]), "", auth.Create))
	await(t, f, second, asynq.TaskStateCompleted)
	worker.Shutdown()
	if f.queries.Count.Load() != 0 || f.cacheCounter.Single.Load() != 2 || f.cacheCounter.Pipelines.Load() != 2 || f.cacheCounter.Transactions.Load() != 1 {
		t.Fatal("hot worker reread SQL or retained a cached exchange-rate value")
	}
	price, err := f.prices.GetPrice(f.ctx, f.codes[0])
	if err != nil || price.RunID != second.TaskID || *price.Amounts.Price != 202000 {
		t.Fatal("hot configuration hid new price input", err)
	}
}
