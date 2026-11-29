//go:build integration

package pipelines_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	configurationstore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/postgres"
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
	prices         pricestore.Repository
	quotes         enginestore.Repository
	configurations configurationstore.Repository
	ids            []int64
	observations   []enginedomain.FetcherObservation
	rate           domain.Result
}

func available(n int64) *enginedomain.FieldResult {
	return &enginedomain.FieldResult{Status: enginedomain.FieldAvailable, Value: &n, Raw: json.RawMessage(`"source value"`)}
}

func setup(t *testing.T, size int) fixture {
	t.Helper()
	ctx, pool, queries := testutil.Postgres(t)
	_, client, counter := testutil.Redis(t)
	f := fixture{ctx: ctx, pool: pool, queries: queries, redis: counter, prices: pricestore.Repository{Client: client}, quotes: enginestore.Repository{Client: client}, configurations: configurationstore.Repository{DB: pool}}
	prefix := uuid.NewString()
	var groupID, providerID, fetcherID, rateID int64
	mustID := func(query string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, query, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	groupID = mustID(`INSERT INTO source_groups (title,code) VALUES ('Group',$1) RETURNING id`, prefix+"-g")
	providerID = mustID(`INSERT INTO providers (group_id,title,code) VALUES ($1,'Provider',$2) RETURNING id`, groupID, prefix+"-p")
	fetcherID = mustID(`INSERT INTO fetchers (provider_id,title,code,request,poll_interval_ns) VALUES ($1,'Request',$2,'{}',1) RETURNING id`, providerID, prefix+"-f")
	rateID = mustID(`INSERT INTO assets (title,code) VALUES ('Dollar',$1) RETURNING id`, prefix+"-USD")
	rows, err := pool.Query(ctx, `INSERT INTO assets (title,code) SELECT 'Asset',$1||'-a-'||n FROM generate_series(1,$2::int) n RETURNING id`, prefix, size)
	if err != nil {
		t.Fatal(err)
	}
	f.ids, err = pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	statements := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO asset_pricing_settings (asset_id,is_active,interval_ns,aggregation,group_priorities) SELECT id,true,5000000000,'mean',jsonb_build_array(jsonb_build_object('GroupCode',$2::text,'Priority',1)) FROM assets WHERE id=ANY($1::bigint[])`, []any{f.ids, prefix + "-g"}},
		{`INSERT INTO symbols (asset_id,title,code,currency) SELECT id,'Symbol',code||'-s','usd' FROM assets WHERE id=ANY($1::bigint[])`, []any{f.ids}},
		{`INSERT INTO symbol_conversions (symbol_id,to_currency,multiplier,divisor,exchange_rate_code,rounding_increment) SELECT id,'rial','1','1',$1,1 FROM symbols`, []any{prefix + "-USD"}},
		{`INSERT INTO extractors (fetcher_id,symbol_id,title,code,format,fields) SELECT $1,id,'Mapping',$2||'-x-'||id,'json','{}' FROM symbols`, []any{fetcherID, prefix}},
	}
	for _, statement := range statements {
		if _, err := pool.Exec(ctx, statement.query, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	n := int64(100000)
	f.rate = domain.Result{RunID: "rate", AssetID: rateID, AssetCode: prefix + "-USD", Status: domain.StatusSuccess, Currency: "rial", Amounts: money.Amounts{Price: &n}, ObservedAt: time.Unix(1, 0).UTC()}
	if err := f.prices.Save(ctx, f.rate); err != nil {
		t.Fatal(err)
	}
	// Native engine writes provide the inputs. No HTTP server or on-read pricing
	// participates in this calculator pipeline test.
	rows, err = pool.Query(ctx, `SELECT s.code,e.code FROM symbols s JOIN extractors e ON e.symbol_id=s.id ORDER BY s.asset_id`)
	if err != nil {
		t.Fatal(err)
	}
	pairs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([2]string, error) {
		var pair [2]string
		err := row.Scan(&pair[0], &pair[1])
		return pair, err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range pairs {
		q := enginedomain.Quote{RunID: "source", SymbolCode: pair[0], ExtractorCode: pair[1], FetcherCode: prefix + "-f", ProviderCode: prefix + "-p", GroupCode: prefix + "-g", Currency: "usd", Status: enginedomain.ExtractorSuccess, ObservedAt: time.Unix(2, 0).UTC(), Fields: enginedomain.Fields{Price: available(101), BuyPrice: available(0), SellPrice: available(103), Fee: available(-1)}}
		f.observations = append(f.observations, enginedomain.FetcherObservation{Run: enginedomain.FetcherRun{RunID: "source", FetcherCode: q.FetcherCode, ProviderCode: q.ProviderCode, Status: enginedomain.FetcherSuccess}, Extractors: []enginedomain.ExtractorObservation{{Quote: q, Run: enginedomain.ExtractorRun{RunID: "source", ExtractorCode: q.ExtractorCode, FetcherCode: q.FetcherCode, SymbolCode: q.SymbolCode, Status: enginedomain.ExtractorSuccess}}}})
	}
	if err := f.quotes.SaveMany(ctx, f.observations); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		codes := []string{f.rate.AssetCode}
		for i, pair := range pairs {
			codes = append(codes, fmt.Sprintf("%s-a-%d", prefix, i+1))
			if err := client.Del(cleanup, "pricing:engine:quotes:"+pair[0], "pricing:engine:extractors:"+pair[1]).Err(); err != nil {
				t.Error(err)
			}
		}
		if err := client.Del(cleanup, "pricing:engine:fetchers:"+prefix+"-f").Err(); err != nil {
			t.Error(err)
		}
		for _, key := range []string{"assets:price", "pricing:calculator:runs"} {
			if err := client.HDel(cleanup, key, codes...).Err(); err != nil {
				t.Error(err)
			}
		}
	})
	f.queries.Count.Store(0)
	f.redis.Reset()
	return f
}

// These ports keep real adapters and assert connection lifetime at phase boundaries.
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
	pricestore.Repository
	f             *fixture
	t             *testing.T
	single, batch int
}

func (s *outputPhase) Save(ctx context.Context, r domain.Result) error {
	s.t.Helper()
	if s.f.pool.Stat().AcquiredConns() != 0 {
		s.t.Fatal("SQL retained through persistence")
	}
	s.single++
	return s.Repository.Save(ctx, r)
}
func (s *outputPhase) SaveMany(ctx context.Context, r []domain.Result) error {
	s.t.Helper()
	if s.f.pool.Stat().AcquiredConns() != 0 {
		s.t.Fatal("SQL retained through batch persistence")
	}
	s.batch++
	return s.Repository.SaveMany(ctx, r)
}
func pipelinePair(t *testing.T, f *fixture) (pipelines.Single, pipelines.Collection, *outputPhase) {
	store := &outputPhase{Repository: f.prices, f: f, t: t}
	return pipelines.Single{Configurations: f.configurations, Quotes: sourcePhase{f, t}, Store: store}, pipelines.Collection{Configurations: f.configurations, Quotes: sourcePhase{f, t}, Store: store}, store
}
func assertCounts(t *testing.T, f fixture) {
	t.Helper()
	if f.queries.Count.Load() != 2 || f.pool.Stat().AcquiredConns() != 0 || f.redis.Single.Load() != 1 || f.redis.Pipelines.Load() != 2 || f.redis.Transactions.Load() != 1 {
		t.Fatalf("queries=%d acquired=%d Redis singles=%d pipelines=%d transactions=%d", f.queries.Count.Load(), f.pool.Stat().AcquiredConns(), f.redis.Single.Load(), f.redis.Pipelines.Load(), f.redis.Transactions.Load())
	}
}

func TestCalculatorPipelineSingleAndCachedExchangeRate(t *testing.T) {
	f := setup(t, 1)
	single, _, store := pipelinePair(t, &f)
	got, err := single.Run(f.ctx, "first", f.ids[0])
	if err != nil || got.Status != domain.StatusSuccess || *got.Amounts.Price != 101000 || *got.Amounts.BuyPrice != 0 || *got.Amounts.SellPrice != 103000 || *got.Amounts.Fee != -1000 || got.Decisions[0].Conversion.Trace.ExchangeRate.AssetCode != f.rate.AssetCode {
		t.Fatalf("single pipeline: %+v, %v", got, err)
	}
	assertCounts(t, f)
	if store.single != 1 || store.batch != 0 {
		t.Fatal("single adapted batch storage")
	}
	cached, err := f.prices.GetPrice(f.ctx, got.AssetCode)
	if err != nil || cached.RunID != "first" || *cached.Amounts.Price != 101000 || len(cached.Decisions[0].Quote.Fields.Price.Raw) == 0 {
		t.Fatal("price or complete source trace not cached", err)
	}
	// Rate changes are read afresh from the final-asset hash.
	n := int64(200000)
	f.rate.Amounts.Price = &n
	if err := f.prices.Save(f.ctx, f.rate); err != nil {
		t.Fatal(err)
	}
	next, err := single.Run(f.ctx, "changed-rate", f.ids[0])
	if err != nil || *next.Amounts.Price != 202000 {
		t.Fatal("rate snapshot was stale", err)
	}
	// A failed source observation replaces its own quote, while the successful
	// final asset price remains readable and the latest failed attempt is separate.
	f.observations[0].Extractors[0].Quote.Status = enginedomain.ExtractorFetchFailed
	f.observations[0].Extractors[0].Run.Status = enginedomain.ExtractorFetchFailed
	if err := f.quotes.Save(f.ctx, f.observations[0]); err != nil {
		t.Fatal(err)
	}
	failed, err := single.Run(f.ctx, "source-failed", f.ids[0])
	if err != nil || failed.Status != domain.StatusUnavailable || failed.Error.Kind != "no_valid_quote" {
		t.Fatalf("unavailable: %+v, %v", failed, err)
	}
	cached, err = f.prices.GetPrice(f.ctx, got.AssetCode)
	if err != nil || cached.RunID != "changed-rate" {
		t.Fatal("failed attempt destroyed successful price", err)
	}
	latest, err := f.prices.GetLatestRun(f.ctx, got.AssetCode)
	if err != nil || latest.RunID != "source-failed" || latest.Decisions[0].Quote.Status != enginedomain.ExtractorFetchFailed {
		t.Fatal("source failure diagnostics were dropped", err)
	}
	// Disabled calculator schedules do not disable explicit manual calculation.
	if _, err := f.pool.Exec(f.ctx, "UPDATE asset_pricing_settings SET is_active=false"); err != nil {
		t.Fatal(err)
	}
	if _, err := single.Run(f.ctx, "manual", f.ids[0]); err != nil {
		t.Fatal("manual depends on schedule flag", err)
	}
}

func TestCalculatorPipelineCollectionHasConstantRoundTrips(t *testing.T) {
	f := setup(t, 100)
	_, collection, store := pipelinePair(t, &f)
	for _, size := range []int{1, 10, 100} {
		f.queries.Count.Store(0)
		f.redis.Reset()
		got, err := collection.RunByAssetIDs(f.ctx, "batch", append(append([]int64{}, f.ids[:size]...), f.ids[0], 999999))
		if err != nil || len(got) != size {
			t.Fatalf("size %d: %d, %v", size, len(got), err)
		}
		for _, value := range got {
			if value.Status != domain.StatusSuccess || *value.Amounts.Price != 101000 {
				t.Fatal("batch calculation differs from scalar")
			}
		}
		assertCounts(t, f)
	}
	if store.single != 0 || store.batch != 3 {
		t.Fatal("collection repeated scalar persistence")
	}
	f.queries.Count.Store(0)
	f.redis.Reset()
	got, err := collection.RunActive(f.ctx, "active")
	if err != nil || len(got) != 100 {
		t.Fatal("active set", err)
	}
	assertCounts(t, f)
	if _, err := f.pool.Exec(f.ctx, "UPDATE asset_pricing_settings SET is_active=false"); err != nil {
		t.Fatal(err)
	}
	f.queries.Count.Store(0)
	f.redis.Reset()
	got, err = collection.RunActive(f.ctx, "disabled")
	if err != nil || len(got) != 0 || f.queries.Count.Load() != 1 || f.redis.Pipelines.Load() != 0 || f.redis.Single.Load() != 0 {
		t.Fatal("disabled active set reached caches", err)
	}
	f.queries.Count.Store(0)
	f.redis.Reset()
	if _, err := collection.RunByAssetIDs(f.ctx, "empty", nil); err != nil || f.queries.Count.Load() != 0 || f.redis.Single.Load() != 0 || f.redis.Pipelines.Load() != 0 {
		t.Fatal("empty set performed I/O", err)
	}
}

func TestCalculatorPipelineCancellationAndCacheReadFailure(t *testing.T) {
	f := setup(t, 1)
	single, collection, store := pipelinePair(t, &f)
	if _, err := single.Run(f.ctx, "invalid", 0); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatal("invalid scalar identity reached configuration", err)
	}
	if _, err := collection.RunByAssetIDs(f.ctx, "invalid", []int64{f.ids[0], -1}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatal("invalid set identity reached configuration", err)
	}
	canceled, cancel := context.WithCancel(f.ctx)
	cancel()
	if _, err := single.Run(canceled, "cancel", f.ids[0]); !errors.Is(err, context.Canceled) {
		t.Fatal("scalar cancellation", err)
	}
	if _, err := collection.RunActive(canceled, "cancel"); !errors.Is(err, context.Canceled) {
		t.Fatal("set cancellation", err)
	}
	if f.queries.Count.Load() != 0 || f.redis.Pipelines.Load() != 0 || store.single != 0 || store.batch != 0 {
		t.Fatal("canceled input reached storage")
	}
	if _, err := single.Run(f.ctx, "seed", f.ids[0]); err != nil {
		t.Fatal(err)
	}
	// Break only this test's symbol key, preserving other sessions and shared hashes.
	key := "pricing:engine:quotes:" + f.observations[0].Extractors[0].Quote.SymbolCode
	if err := f.quotes.Client.Del(f.ctx, key).Err(); err != nil {
		t.Fatal(err)
	}
	if err := f.quotes.Client.Set(f.ctx, key, "wrong-type", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := single.Run(f.ctx, "failed-read", f.ids[0]); err == nil {
		t.Fatal("native cache failure ignored")
	}
	if store.single != 1 {
		t.Fatal("cache read failure reached persistence")
	}
	price, err := f.prices.GetPrice(f.ctx, strings.TrimSuffix(f.observations[0].Extractors[0].Quote.SymbolCode, "-s"))
	if err != nil || price == nil || price.RunID != "seed" {
		t.Fatal("read failure modified successful snapshot", err)
	}
}
