//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.uber.org/fx"

	"github.com/PapilioVPN/price-api/internal/modules/catalog"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles"
	bubbleruns "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/httpapi/runs"
	bubblestore "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/redis"
	calculatordomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/redis"
	groupstore "github.com/PapilioVPN/price-api/internal/modules/sources/groups/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/shared/money"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

type runRuntime struct {
	ctx       context.Context
	router    http.Handler
	pool      *pgxpool.Pool
	queries   *testutil.QueryCounter
	cache     *testutil.RedisCounter
	store     bubblestore.Repository
	prices    pricestore.Repository
	sources   enginestore.Repository
	queue     *asynq.Client
	mux       *asynq.ServeMux
	inspector *asynq.Inspector
	options   asynq.RedisConnOpt
	config    settings.BubblesConfig
	codes     []string
	rateCode  string
}

func newRunRuntime(t *testing.T, count int, moduleOptions ...fx.Option) *runRuntime {
	t.Helper()
	ctx, pool, queries := testutil.Postgres(t)
	_, client, counter := testutil.Redis(t)
	queue, mux, policy, _ := testutil.Jobs(t)
	options, err := asynq.ParseRedisURI(os.Getenv("TEST_PRICE_JOBS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	f := &runRuntime{ctx: ctx, pool: pool, queries: queries, cache: counter, store: bubblestore.Repository{Client: client},
		prices: pricestore.Repository{Client: client}, sources: enginestore.Repository{Client: client}, queue: queue, mux: mux,
		options: options, inspector: asynq.NewInspector(options), config: settings.BubblesConfig{Queue: policy.Queue, Timeout: 5 * time.Second, Retention: time.Hour}}
	t.Cleanup(func() { _ = f.inspector.Close() })
	var router chi.Router
	app := fx.New(fx.NopLogger, fx.Supply(settings.BridgeConfig{}), fx.Supply(pool, client, queue, mux, f.config, groupstore.Repository{DB: pool},
		settings.HTTPConfig{MaxBodyBytes: 8192, MaxBatchSize: 100, RequestTimeout: time.Second, DefaultLimit: 2, MaxLimit: 100},
		settings.AuthConfig{Key: signingKey, PricingScope: scope}),
		fx.Provide(func() chi.Router { return chi.NewRouter() }), catalog.Module, bubbles.Module, fx.Options(moduleOptions...), fx.Populate(&router))
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	f.router = router
	prefix := uuid.NewString()
	f.rateCode = prefix + "-rate"
	var rateID int64
	if err := pool.QueryRow(ctx, "INSERT INTO assets(title,code) VALUES('Dollar',$1) RETURNING id", f.rateCode).Scan(&rateID); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `INSERT INTO assets(title,code)
		SELECT 'Asset',$1||'-a'||lpad(n::text,3,'0') FROM generate_series(1,$2::int) n RETURNING id,code`, prefix, count)
	if err != nil {
		t.Fatal(err)
	}
	amount := func(n int64) *int64 { return &n }
	assets, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (calculatordomain.Result, error) {
		value := calculatordomain.Result{RunID: "domestic", Status: calculatordomain.StatusSuccess, Currency: "rial",
			Amounts: money.Amounts{Price: amount(200000), BuyPrice: amount(199000), SellPrice: amount(201000), Fee: amount(20)}}
		err := row.Scan(&value.AssetID, &value.AssetCode)
		return value, err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range assets {
		f.codes = append(f.codes, value.AssetCode)
	}
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO bubbles(title,code) SELECT title,code FROM assets WHERE id<>$1`, []any{rateID}},
		{`INSERT INTO source_groups(title,code) VALUES('Group',$1)`, []any{prefix + "-g"}},
		{`INSERT INTO providers(group_id,title,code) SELECT id,'Provider',$1||'-p' FROM source_groups`, []any{prefix}},
		{`INSERT INTO fetchers(provider_id,title,code,request,poll_interval_ns) SELECT id,'Fetcher',$1||'-f','{}',1 FROM providers`, []any{prefix}},
		{`INSERT INTO symbols(asset_id,title,code,currency) SELECT id,'Ounce',code||'-s','usd' FROM assets WHERE id<>$1`, []any{rateID}},
		{`INSERT INTO symbol_conversions(symbol_id,to_currency,multiplier,divisor,exchange_rate_code,rounding_increment) SELECT id,'rial','1','1',$1,1 FROM symbols`, []any{f.rateCode}},
		{`INSERT INTO extractors(fetcher_id,symbol_id,title,code,format,fields) SELECT f.id,s.id,'Mapping',s.code,'json','{}' FROM fetchers f CROSS JOIN symbols s`, nil},
		{`INSERT INTO bubble_pricing_settings(bubble_code,symbol_codes,aggregation,group_priorities)
		 SELECT code,ARRAY[code||'-s'],'mean',jsonb_build_array(jsonb_build_object('GroupCode',$1::text||'-g','Priority',0)) FROM bubbles`, []any{prefix}},
	} {
		if _, err := pool.Exec(ctx, statement.sql, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	assets = append(assets, calculatordomain.Result{RunID: "rate", AssetID: rateID, AssetCode: f.rateCode, Status: calculatordomain.StatusSuccess,
		Currency: "rial", Amounts: money.Amounts{Price: amount(100000)}, ObservedAt: time.Unix(1, 0).UTC()})
	if err := f.prices.SaveMany(ctx, assets); err != nil {
		t.Fatal(err)
	}
	observation := enginedomain.FetcherObservation{Run: enginedomain.FetcherRun{RunID: "fetch", FetcherCode: prefix + "-f", ProviderCode: prefix + "-p", Status: enginedomain.FetcherSuccess}}
	for _, code := range f.codes {
		field := func(n int64) *enginedomain.FieldResult {
			return &enginedomain.FieldResult{Value: amount(n), Status: enginedomain.FieldAvailable, Raw: json.RawMessage(`"bubble-source-value"`)}
		}
		q := enginedomain.Quote{RunID: "fetch", SymbolCode: code + "-s", ExtractorCode: code + "-s", FetcherCode: prefix + "-f",
			ProviderCode: prefix + "-p", GroupCode: prefix + "-g", Currency: "usd", Status: enginedomain.ExtractorSuccess, ObservedAt: time.Unix(2, 0).UTC(),
			Fields: enginedomain.Fields{Price: field(101), BuyPrice: field(0), SellPrice: field(103), Fee: field(-1)}}
		observation.Extractors = append(observation.Extractors, enginedomain.ExtractorObservation{Quote: q,
			Run: enginedomain.ExtractorRun{RunID: "fetch", ExtractorCode: q.ExtractorCode, FetcherCode: q.FetcherCode, SymbolCode: q.SymbolCode, Status: enginedomain.ExtractorSuccess}})
	}
	if err := f.sources.Save(ctx, observation); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, err := client.Pipelined(cleanup, func(pipe redis.Pipeliner) error {
			for _, code := range f.codes {
				pipe.Del(cleanup, "pricing:engine:quotes:"+code+"-s", "pricing:engine:extractors:"+code+"-s")
			}
			pipe.Del(cleanup, "pricing:engine:fetchers:"+prefix+"-f")
			for _, key := range []string{"bubbles:price", "pricing:bubbles:runs"} {
				pipe.HDel(cleanup, key, f.codes...)
			}
			for _, key := range []string{"assets:price", "pricing:calculator:runs"} {
				pipe.HDel(cleanup, key, append(append([]string{}, f.codes...), f.rateCode)...)
			}
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	})
	f.queries.Count.Store(0)
	f.cache.Reset()
	return f
}

func runPath(code string) string {
	return "/admin/bubbles/codes/" + url.PathEscape(code) + "/pricing/runs"
}

func postRun(t *testing.T, f *runRuntime, path, body string, mask uint64) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if mask != 0 {
		r.Header.Set("Authorization", "Bearer "+token(t, scope, mask))
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	return w
}

func acceptedRun(t *testing.T, w *httptest.ResponseRecorder) bubbleruns.Response {
	t.Helper()
	var result struct {
		Data bubbleruns.Response `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != 202 || w.Header().Get("Cache-Control") != "no-store" || result.Data.TaskID == "" {
		t.Fatalf("receipt: %d %s %v", w.Code, w.Body.String(), err)
	}
	return result.Data
}

func awaitRun(t *testing.T, f *runRuntime, receipt bubbleruns.Response, state asynq.TaskState) *asynq.TaskInfo {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		info, err := f.inspector.GetTaskInfo(receipt.Queue, receipt.TaskID)
		if err == nil && info.State == state {
			return info
		}
		if time.Now().After(deadline) {
			t.Fatalf("task did not reach %v: %+v %v", state, info, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func startRunWorker(t *testing.T, f *runRuntime, mux *asynq.ServeMux, shutdown time.Duration) *asynq.Server {
	t.Helper()
	worker := asynq.NewServer(f.options, asynq.Config{Concurrency: 1, Queues: map[string]int{f.config.Queue: 1},
		TaskCheckInterval: 10 * time.Millisecond, ShutdownTimeout: shutdown})
	if err := worker.Start(mux); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(worker.Shutdown)
	return worker
}
