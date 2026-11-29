//go:build integration

package pipelines_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/pipelines"
	derivationpg "github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/shared/money"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

type fixture struct {
	ctx        context.Context
	pool       *pgxpool.Pool
	queries    *testutil.QueryCounter
	cache      *redis.Client
	counter    *testutil.RedisCounter
	prices     pricestore.Repository
	cfg        derivationpg.Configurations
	single     pipelines.Single
	collection pipelines.Collection
	source     string
	codes      []string
}

func newFixture(t *testing.T, size int) *fixture {
	t.Helper()
	ctx, pool, queries := testutil.Postgres(t)
	_, cache, counter := testutil.Redis(t)
	prefix := uuid.NewString()
	f := &fixture{ctx: ctx, pool: pool, queries: queries, cache: cache, counter: counter, source: prefix + "-base", prices: pricestore.Repository{Client: cache}, cfg: derivationpg.Configurations{DB: pool}}
	if _, err := pool.Exec(ctx, "INSERT INTO assets(title,code) VALUES('Base',$1)", f.source); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `WITH a AS (INSERT INTO assets(title,code) SELECT 'Destination',$1||'-d-'||n FROM generate_series(1,$2::int)n RETURNING code)
 INSERT INTO asset_derivations(asset_code,source_asset_code,multiplier,divisor,rounding_increment) SELECT code,$3,'4.331802','1',1000 FROM a`, prefix, size, f.source); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= size; i++ {
		f.codes = append(f.codes, fmt.Sprintf("%s-d-%d", prefix, i))
	}
	f.single = pipelines.Single{Configurations: f.cfg, Prices: f.prices}
	f.collection = pipelines.Collection{Configurations: f.cfg, Prices: f.prices}
	t.Cleanup(func() {
		codes := append(append([]string{}, f.codes...), f.source)
		for _, key := range []string{"assets:price", "pricing:calculator:runs"} {
			_ = cache.HDel(context.Background(), key, codes...).Err()
		}
	})
	var id int64
	if err := pool.QueryRow(ctx, "SELECT id FROM assets WHERE code=$1", f.source).Scan(&id); err != nil {
		t.Fatal(err)
	}
	base := pricedomain.Result{RunID: "base", AssetID: id, AssetCode: f.source, Status: pricedomain.StatusSuccess, Currency: "rial", CalculatedAt: time.Now().UTC(), ObservedAt: time.Now().UTC(), Amounts: money.Amounts{Price: new(int64(10000000)), BuyPrice: new(int64(0)), SellPrice: new(int64(12000000)), Fee: new(int64(-1000))}}
	if err := f.prices.Save(ctx, base); err != nil {
		t.Fatal(err)
	}
	f.reset()
	return f
}
func (f *fixture) reset() { f.queries.Count.Store(0); f.counter.Reset() }
func (f *fixture) assertIO(t *testing.T, sql, single, tx int64) {
	t.Helper()
	if f.queries.Count.Load() != sql || f.counter.Single.Load() != single || f.counter.Transactions.Load() != tx || f.counter.Pipelines.Load() != tx || f.pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("SQL=%d Redis=%d pipeline=%d tx=%d acquired=%d", f.queries.Count.Load(), f.counter.Single.Load(), f.counter.Pipelines.Load(), f.counter.Transactions.Load(), f.pool.Stat().AcquiredConns())
	}
}
func assertPrice(t *testing.T, v pricedomain.Result) {
	t.Helper()
	if v.Status != pricedomain.StatusSuccess || v.Amounts.Price == nil || *v.Amounts.Price != 43318000 || v.Amounts.BuyPrice == nil || *v.Amounts.BuyPrice != 0 || v.Amounts.SellPrice == nil || *v.Amounts.SellPrice != 51982000 || v.Amounts.Fee == nil || *v.Amounts.Fee != -4000 || v.Derivation == nil || v.Derivation.Source == nil || v.Derivation.Source.RunID != "base" {
		t.Fatalf("incomplete derived result: %+v", v)
	}
}
