//go:build integration

package pipelines_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	configurationstore "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/postgres"
	bubblestore "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/redis"
	calculatordomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/redis"
	"github.com/PapilioVPN/price-api/internal/shared/money"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

type fixture struct {
	ctx            context.Context
	pool           *pgxpool.Pool
	queries        *testutil.QueryCounter
	redis          *testutil.RedisCounter
	configurations configurationstore.Configurations
	prices         pricestore.Repository
	quotes         enginestore.Repository
	bubbles        bubblestore.Repository
	codes          []string
	observation    enginedomain.FetcherObservation
	assets         []calculatordomain.Result
}

func available(n int64) *enginedomain.FieldResult {
	return &enginedomain.FieldResult{Status: enginedomain.FieldAvailable, Value: &n, Raw: json.RawMessage(`"source value"`)}
}

func setup(t *testing.T, size int) fixture {
	t.Helper()
	ctx, pool, queries := testutil.Postgres(t)
	_, client, counter := testutil.Redis(t)
	f := fixture{ctx: ctx, pool: pool, queries: queries, redis: counter,
		configurations: configurationstore.Configurations{DB: pool}, prices: pricestore.Repository{Client: client},
		quotes: enginestore.Repository{Client: client}, bubbles: bubblestore.Repository{Client: client}}
	prefix := uuid.NewString()
	mustID := func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	groupID := mustID(`INSERT INTO source_groups(title,code) VALUES('World',$1) RETURNING id`, prefix+"-g")
	providerID := mustID(`INSERT INTO providers(group_id,title,code) VALUES($1,'Provider',$2) RETURNING id`, groupID, prefix+"-p")
	fetcherID := mustID(`INSERT INTO fetchers(provider_id,title,code,request,poll_interval_ns) VALUES($1,'Fetcher',$2,'{}',1) RETURNING id`, providerID, prefix+"-f")
	rateID := mustID(`INSERT INTO assets(title,code) VALUES('Dollar',$1) RETURNING id`, prefix+"-usd")
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO assets(title,code) SELECT 'Asset',$1||'-a'||lpad(n::text,3,'0') FROM generate_series(1,$2::int) n`, []any{prefix, size}},
		{`INSERT INTO bubbles(title,code) SELECT title,code FROM assets WHERE id<>$1`, []any{rateID}},
		{`INSERT INTO bubble_pricing_settings(bubble_code,symbol_codes,aggregation,group_priorities)
		 SELECT code,ARRAY[code||'-world'],'mean',jsonb_build_array(jsonb_build_object('GroupCode',$1::text,'Priority',0)) FROM bubbles`, []any{prefix + "-g"}},
		{`INSERT INTO symbols(asset_id,title,code,currency) SELECT id,'World',code||'-world','usd' FROM assets WHERE id<>$1`, []any{rateID}},
		{`INSERT INTO symbols(asset_id,title,code,currency) SELECT id,'Domestic',code||'-local','rial' FROM assets WHERE id<>$1`, []any{rateID}},
		{`INSERT INTO symbol_conversions(symbol_id,to_currency,multiplier,divisor,exchange_rate_code,rounding_increment)
		 SELECT id,'rial','1','2',$1,1 FROM symbols WHERE currency='usd'`, []any{prefix + "-usd"}},
		{`INSERT INTO extractors(fetcher_id,symbol_id,title,code,format,fields) SELECT $1,id,'Mapping',code,'json','{}' FROM symbols`, []any{fetcherID}},
	} {
		if _, err := pool.Exec(ctx, statement.sql, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	// There are intentionally no asset_pricing_settings rows. Bubble reference
	// eligibility and policy must remain independent of the domestic scheduler.
	rows, err := pool.Query(ctx, `SELECT id,code FROM assets WHERE id<>$1 ORDER BY code`, rateID)
	if err != nil {
		t.Fatal(err)
	}
	f.assets, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (calculatordomain.Result, error) {
		var value calculatordomain.Result
		err := row.Scan(&value.AssetID, &value.AssetCode)
		value.RunID, value.Status, value.Currency = "domestic", calculatordomain.StatusSuccess, "rial"
		value.Amounts = money.Amounts{Price: available(100000).Value, BuyPrice: available(99000).Value,
			SellPrice: available(101000).Value, Fee: available(20).Value}
		return value, err
	})
	if err != nil {
		t.Fatal(err)
	}
	f.observation = enginedomain.FetcherObservation{Run: enginedomain.FetcherRun{RunID: "fetch", FetcherCode: prefix + "-f", ProviderCode: prefix + "-p", Status: enginedomain.FetcherSuccess}}
	for _, asset := range f.assets {
		f.codes = append(f.codes, asset.AssetCode)
		code := asset.AssetCode + "-world"
		quote := enginedomain.Quote{RunID: "fetch", SymbolCode: code, ExtractorCode: code, FetcherCode: prefix + "-f",
			ProviderCode: prefix + "-p", GroupCode: prefix + "-g", Currency: "usd", Status: enginedomain.ExtractorSuccess,
			ObservedAt: time.Unix(1, 0).UTC(), Fields: enginedomain.Fields{Price: available(101), BuyPrice: available(0), SellPrice: available(103), Fee: available(-1)}}
		f.observation.Extractors = append(f.observation.Extractors, enginedomain.ExtractorObservation{Quote: quote,
			Run: enginedomain.ExtractorRun{RunID: "fetch", SymbolCode: code, ExtractorCode: code, FetcherCode: quote.FetcherCode, Status: enginedomain.ExtractorSuccess}})
	}
	rate := calculatordomain.Result{RunID: "rate", AssetID: rateID, AssetCode: prefix + "-usd", Status: calculatordomain.StatusSuccess,
		Currency: "rial", Amounts: money.Amounts{Price: available(100000).Value}, ObservedAt: time.Unix(2, 0).UTC()}
	if err := f.prices.SaveMany(ctx, append(append([]calculatordomain.Result{}, f.assets...), rate)); err != nil {
		t.Fatal(err)
	}
	if err := f.quotes.Save(ctx, f.observation); err != nil {
		t.Fatal(err)
	}
	// An unselected symbol's corrupt cache must never enter the read set.
	for _, code := range f.codes {
		if err := client.Set(ctx, "pricing:engine:quotes:"+code+"-local", "wrong-type", 0).Err(); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, err := client.Pipelined(cleanup, func(pipe redis.Pipeliner) error {
			for _, code := range f.codes {
				pipe.Del(cleanup, "pricing:engine:quotes:"+code+"-world", "pricing:engine:quotes:"+code+"-local", "pricing:engine:extractors:"+code+"-world")
			}
			pipe.Del(cleanup, "pricing:engine:fetchers:"+prefix+"-f")
			for _, key := range []string{"bubbles:price", "pricing:bubbles:runs"} {
				pipe.HDel(cleanup, key, f.codes...)
			}
			for _, key := range []string{"assets:price", "pricing:calculator:runs"} {
				pipe.HDel(cleanup, key, append(append([]string{}, f.codes...), rate.AssetCode)...)
			}
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	})
	f.queries.Count.Store(0)
	f.redis.Reset()
	return f
}

type sourcePhase struct {
	f *fixture
	t *testing.T
}

func (s sourcePhase) GetQuotesBySymbolCodes(ctx context.Context, codes []string) (map[string][]enginedomain.Quote, error) {
	s.t.Helper()
	if s.f.pool.Stat().AcquiredConns() != 0 {
		s.t.Fatal("SQL connection escaped configuration phase")
	}
	return s.f.quotes.GetQuotesBySymbolCodes(ctx, codes)
}

type outputPhase struct {
	bubblestore.Repository
	f             *fixture
	t             *testing.T
	single, batch int
}

func (s *outputPhase) Save(ctx context.Context, value domain.Result) error {
	s.t.Helper()
	if s.f.pool.Stat().AcquiredConns() != 0 {
		s.t.Fatal("SQL connection retained through persistence")
	}
	s.single++
	return s.Repository.Save(ctx, value)
}

func (s *outputPhase) SaveMany(ctx context.Context, values []domain.Result) error {
	s.t.Helper()
	if s.f.pool.Stat().AcquiredConns() != 0 {
		s.t.Fatal("SQL connection retained through batch persistence")
	}
	s.batch++
	return s.Repository.SaveMany(ctx, values)
}

func pipelinePair(t *testing.T, f *fixture) (pipelines.Single, pipelines.Collection, *outputPhase) {
	store := &outputPhase{Repository: f.bubbles, f: f, t: t}
	return pipelines.Single{Configurations: f.configurations, Quotes: sourcePhase{f, t}, Prices: f.prices, Store: store},
		pipelines.Collection{Configurations: f.configurations, Quotes: sourcePhase{f, t}, Prices: f.prices, Store: store}, store
}

func assertCounts(t *testing.T, f fixture) {
	t.Helper()
	if f.queries.Count.Load() != 2 || f.pool.Stat().AcquiredConns() != 0 ||
		f.redis.Single.Load() != 1 || f.redis.Pipelines.Load() != 2 || f.redis.Transactions.Load() != 1 {
		t.Fatalf("queries=%d acquired=%d Redis singles=%d pipelines=%d transactions=%d", f.queries.Count.Load(),
			f.pool.Stat().AcquiredConns(), f.redis.Single.Load(), f.redis.Pipelines.Load(), f.redis.Transactions.Load())
	}
}

func TestBubblePipelineSingleStoresTraceAndPreservesSuccessfulPrice(t *testing.T) {
	f := setup(t, 1)
	single, _, store := pipelinePair(t, &f)
	got, err := single.Run(f.ctx, "first", f.codes[0])
	if err != nil || got.Status != domain.StatusSuccess || *got.Price != 49500 ||
		*got.Reference.Amounts.Price != 50500 || *got.Reference.Amounts.BuyPrice != 0 || *got.Reference.Amounts.Fee != -500 {
		t.Fatalf("bubble: %+v, %v", got, err)
	}
	assertCounts(t, f)
	if store.single != 1 || store.batch != 0 {
		t.Fatal("single used batch persistence")
	}
	cached, err := f.bubbles.GetPrice(f.ctx, f.codes[0])
	if err != nil || !reflect.DeepEqual(cached, &got) || !reflect.DeepEqual(*cached.Asset, f.assets[0]) ||
		len(cached.Reference.Decisions[0].Quote.Fields.Price.Raw) == 0 {
		t.Fatal("complete inputs/amounts/conversion steps were not stored", err)
	}
	// Current committed conversion changes are used on the next execution.
	if _, err := f.pool.Exec(f.ctx, "UPDATE symbol_conversions SET divisor='4'"); err != nil {
		t.Fatal(err)
	}
	next, err := single.Run(f.ctx, "changed", f.codes[0])
	if err != nil || *next.Price != 74750 {
		t.Fatal("conversion configuration was stale", err)
	}
	quote := &f.observation.Extractors[0]
	quote.Quote.Status, quote.Run.Status = enginedomain.ExtractorFetchFailed, enginedomain.ExtractorFetchFailed
	if err := f.quotes.Save(f.ctx, f.observation); err != nil {
		t.Fatal(err)
	}
	failed, err := single.Run(f.ctx, "failed", f.codes[0])
	if err != nil || failed.Status != domain.StatusUnavailable || failed.Price != nil {
		t.Fatalf("unavailable attempt: %+v %v", failed, err)
	}
	price, err := f.bubbles.GetPrice(f.ctx, f.codes[0])
	if err != nil || price.RunID != "changed" {
		t.Fatal("failure replaced successful bubble", err)
	}
	latest, err := f.bubbles.GetLatestRun(f.ctx, f.codes[0])
	if err != nil || !reflect.DeepEqual(latest, &failed) || latest.Reference.Decisions[0].Quote.Status != enginedomain.ExtractorFetchFailed {
		t.Fatal("failed attempt lost source diagnostics", err)
	}
	domestic, err := f.prices.GetPrice(f.ctx, f.codes[0])
	if err != nil || !reflect.DeepEqual(domestic, &f.assets[0]) {
		t.Fatal("bubble valuation overwrote domestic price", err)
	}
}

func TestBubblePipelineCollectionsHaveConstantRoundTrips(t *testing.T) {
	f := setup(t, 123)
	_, collection, store := pipelinePair(t, &f)
	for _, size := range []int{1, 10, 100} {
		f.queries.Count.Store(0)
		f.redis.Reset()
		codes := append(append([]string{}, f.codes[:size]...), f.codes[0], "missing")
		got, err := collection.RunByCodes(f.ctx, "batch", codes)
		if err != nil || len(got) != size {
			t.Fatalf("size %d: %d %v", size, len(got), err)
		}
		for _, value := range got {
			if value.Status != domain.StatusSuccess || *value.Price != 49500 {
				t.Fatal("batch differs from single calculation")
			}
		}
		assertCounts(t, f)
	}
	if store.single != 0 || store.batch != 3 {
		t.Fatal("collection repeated scalar writes")
	}
	f.queries.Count.Store(0)
	f.redis.Reset()
	all, err := collection.RunActive(f.ctx, "all")
	if err != nil || len(all) != 123 {
		t.Fatal("complete active set was truncated", len(all), err)
	}
	assertCounts(t, f)
	// One bad quote is retained as its own failed attempt without blocking peers.
	f.observation.Extractors[0].Quote.Status = enginedomain.ExtractorFetchFailed
	f.observation.Extractors[0].Run.Status = enginedomain.ExtractorFetchFailed
	if err := f.quotes.Save(f.ctx, f.observation); err != nil {
		t.Fatal(err)
	}
	mixed, err := collection.RunByCodes(f.ctx, "mixed", f.codes[:2])
	if err != nil || len(mixed) != 2 || mixed[0].Status != domain.StatusUnavailable || mixed[1].Status != domain.StatusSuccess {
		t.Fatal("source failure blocked peers", err)
	}
	prices, err := f.bubbles.GetPrices(f.ctx, f.codes[:2])
	if err != nil || prices[f.codes[0]].RunID != "all" || prices[f.codes[1]].RunID != "mixed" {
		t.Fatal("mixed bulk write lost successful prices", err)
	}
}

func TestBubblePipelineEligibilityAndEmptyScopes(t *testing.T) {
	f := setup(t, 1)
	single, collection, store := pipelinePair(t, &f)
	for _, table := range []string{"bubbles", "assets", "symbols", "extractors", "fetchers", "providers", "source_groups"} {
		if _, err := f.pool.Exec(f.ctx, "UPDATE "+table+" SET is_active=false"); err != nil {
			t.Fatal(err)
		}
		got, err := single.Run(f.ctx, "inactive", f.codes[0])
		if table == "bubbles" || table == "assets" {
			if !errors.Is(err, domain.ErrNotFound) {
				t.Fatal("inactive owner remained executable", table, err)
			}
		} else if err != nil || got.Status != domain.StatusUnavailable {
			t.Fatal("inactive reference remained eligible", table, err)
		}
		if _, err := f.pool.Exec(f.ctx, "UPDATE "+table+" SET is_active=true"); err != nil {
			t.Fatal(err)
		}
	}
	f.queries.Count.Store(0)
	f.redis.Reset()
	if got, err := collection.RunByCodes(f.ctx, "empty", nil); err != nil || got == nil || len(got) != 0 {
		t.Fatal("empty scope", err)
	}
	if f.queries.Count.Load() != 0 || f.redis.Pipelines.Load() != 0 || f.redis.Single.Load() != 0 {
		t.Fatal("empty scope performed I/O")
	}
	if _, err := f.pool.Exec(f.ctx, "UPDATE bubbles SET is_active=false"); err != nil {
		t.Fatal(err)
	}
	f.queries.Count.Store(0)
	f.redis.Reset()
	writes := store.batch
	if got, err := collection.RunActive(f.ctx, "disabled"); err != nil || len(got) != 0 || store.batch != writes ||
		f.queries.Count.Load() != 1 || f.redis.Pipelines.Load() != 0 || f.redis.Single.Load() != 0 {
		t.Fatal("ineligible set reached caches", err)
	}
}

func TestBubblePipelineReadAndWriteFailures(t *testing.T) {
	f := setup(t, 1)
	single, collection, store := pipelinePair(t, &f)
	if _, err := single.Run(f.ctx, "seed", f.codes[0]); err != nil {
		t.Fatal(err)
	}
	key := "pricing:engine:quotes:" + f.codes[0] + "-world"
	if err := f.quotes.Client.Del(f.ctx, key).Err(); err != nil {
		t.Fatal(err)
	}
	if err := f.quotes.Client.Set(f.ctx, key, "wrong-type", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := single.Run(f.ctx, "read-failure", f.codes[0]); err == nil || store.single != 1 {
		t.Fatal("read failure reached write phase", err)
	}
	if _, err := collection.RunByCodes(f.ctx, "read-failure", f.codes); err == nil || store.batch != 0 {
		t.Fatal("set read failure reached write phase", err)
	}
	if err := f.quotes.Client.Del(f.ctx, key).Err(); err != nil {
		t.Fatal(err)
	}
	if err := f.quotes.Save(f.ctx, f.observation); err != nil {
		t.Fatal(err)
	}
	closed := redis.NewClient(f.bubbles.Client.Options())
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	single.Store = bubblestore.Repository{Client: closed}
	got, err := single.Run(f.ctx, "write-failure", f.codes[0])
	if !errors.Is(err, redis.ErrClosed) || got.Status != domain.StatusSuccess || got.Price == nil {
		t.Fatal("write failure hid attempted result or cause", err)
	}
	collection.Store = bubblestore.Repository{Client: closed}
	values, err := collection.RunByCodes(f.ctx, "write-failure", f.codes)
	if !errors.Is(err, redis.ErrClosed) || len(values) != 1 || values[0].Price == nil {
		t.Fatal("set write failure hid attempted results", err)
	}
	latest, err := f.bubbles.GetLatestRun(f.ctx, f.codes[0])
	if err != nil || latest.RunID != "seed" {
		t.Fatal("failed coordination modified cached attempt", err)
	}
	if _, err := f.pool.Exec(f.ctx, "ALTER TABLE bubble_pricing_settings RENAME TO unavailable_settings"); err != nil {
		t.Fatal(err)
	}
	var native *pgconn.PgError
	if _, err := single.Run(f.ctx, "sql-failure", f.codes[0]); !errors.As(err, &native) || native.Code != "42P01" {
		t.Fatal("SQL cause was lost", err)
	}
	if f.pool.Stat().AcquiredConns() != 0 {
		t.Fatal("failed projection retained SQL connection")
	}
}

func TestBubblePipelineRejectsInvalidAndCanceledWorkBeforeIO(t *testing.T) {
	f := setup(t, 1)
	single, collection, store := pipelinePair(t, &f)
	if _, err := single.Run(f.ctx, "run", " "); !errors.Is(err, domain.ErrInvalidRun) {
		t.Fatal(err)
	}
	if _, err := collection.RunByCodes(f.ctx, "run", []string{f.codes[0], ""}); !errors.Is(err, domain.ErrInvalidRun) {
		t.Fatal(err)
	}
	if _, err := collection.RunActive(f.ctx, " "); !errors.Is(err, domain.ErrInvalidRun) {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(f.ctx)
	cancel()
	if _, err := single.Run(canceled, "run", f.codes[0]); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := collection.RunByCodes(canceled, "run", f.codes); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if f.queries.Count.Load() != 0 || f.redis.Single.Load() != 0 || f.redis.Pipelines.Load() != 0 || store.single != 0 || store.batch != 0 {
		t.Fatal("invalid/canceled work reached storage")
	}
	// Both scalar and set query errors retain cancellation and release rows.
	if _, err := f.configurations.GetByCode(canceled, f.codes[0]); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := f.configurations.GetByCodes(canceled, f.codes); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if f.pool.Stat().AcquiredConns() != 0 {
		t.Fatal("canceled projection leaked connection")
	}
}
