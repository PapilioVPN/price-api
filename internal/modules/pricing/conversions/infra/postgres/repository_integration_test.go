//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func fixture(t *testing.T, size int) (context.Context, *pgxpool.Pool, *testutil.QueryCounter, []int64) {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	if _, err := pool.Exec(ctx, "INSERT INTO assets (title, code) VALUES ('Gold', 'GOLD'), ('Dollar', 'USD')"); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `INSERT INTO symbols (asset_id, title, code, currency, is_active)
		SELECT a.id, 'Symbol ' || n, 'SYMBOL_' || n, 'usd', FALSE FROM assets a
		CROSS JOIN generate_series(1,$1::int) n WHERE a.code='GOLD' RETURNING id`, size)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	return ctx, pool, counter, ids
}

func configuration(id int64) domain.Conversion {
	return domain.Conversion{SymbolID: id, ToCurrency: "rial", Multiplier: "0.750", Divisor: "31.1034768",
		ExchangeRateCode: "USD", RoundingIncrement: 100}
}

func queries(t *testing.T, pool *pgxpool.Pool, counter *testutil.QueryCounter, want int64) {
	t.Helper()
	if counter.Count.Load() != want || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("queries=%d want=%d acquired=%d", counter.Count.Load(), want, pool.Stat().AcquiredConns())
	}
}

func TestConversionRepositoryLifecycleAndNativeErrors(t *testing.T) {
	ctx, pool, counter, ids := fixture(t, 2)
	repo := postgres.Repository{DB: pool}
	if got, err := repo.GetBySymbolID(ctx, ids[0]); err != nil || got != nil {
		t.Fatalf("missing conversion: %+v, %v", got, err)
	}
	input := configuration(ids[0])
	input.AssetCode, input.SymbolCode, input.FromCurrency = "ignored", "ignored", "rial"
	counter.Count.Store(0)
	saved, err := repo.Save(ctx, input)
	if err != nil || saved.AssetCode != "GOLD" || saved.SymbolCode != "SYMBOL_1" || saved.FromCurrency != "usd" ||
		saved.Multiplier != "0.750" || saved.Divisor != "31.1034768" || saved.CreatedAt.IsZero() {
		t.Fatalf("save or current catalog context: %+v, %v", saved, err)
	}
	queries(t, pool, counter, 1)
	counter.Count.Store(0)
	if got, err := repo.GetBySymbolID(ctx, ids[0]); err != nil || !reflect.DeepEqual(got, &saved) {
		t.Fatalf("read: %+v, %v", got, err)
	}
	queries(t, pool, counter, 1)
	input.Multiplier, input.Divisor, input.ExchangeRateCode, input.RoundingIncrement = "1", "1", "", 1
	replaced, err := repo.Save(ctx, input)
	if err != nil || replaced.ExchangeRateCode != "" || replaced.Multiplier != "1" || !replaced.CreatedAt.Equal(saved.CreatedAt) {
		t.Fatalf("complete replacement: %+v, %v", replaced, err)
	}
	// Storage does not impose currency/rate business policy; the service owns it.
	if _, err := pool.Exec(ctx, "UPDATE symbols SET currency='rial' WHERE id=$1", ids[0]); err != nil {
		t.Fatal(err)
	}
	current, err := repo.GetBySymbolID(ctx, ids[0])
	if err != nil || current == nil || current.FromCurrency != "rial" {
		t.Fatalf("stale catalog projection: %+v, %v", current, err)
	}
	counter.Count.Store(0)
	if got, err := repo.Delete(ctx, ids[0]); err != nil || !reflect.DeepEqual(got, current) {
		t.Fatalf("delete: %+v, %v", got, err)
	}
	queries(t, pool, counter, 1)
	if got, err := repo.Delete(ctx, ids[0]); err != nil || got != nil {
		t.Fatalf("repeat delete: %+v, %v", got, err)
	}
	_, err = repo.Save(ctx, configuration(-1))
	var native *pgconn.PgError
	if !errors.Is(err, domain.ErrSymbolNotFound) || !errors.As(err, &native) || native.Code != "23503" {
		t.Fatalf("missing parent lost native cause: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := repo.GetAll(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
}

func TestConversionRepositorySetQueryCounts(t *testing.T) {
	ctx, pool, counter, ids := fixture(t, 100)
	if _, err := pool.Exec(ctx, `INSERT INTO symbol_conversions
		(symbol_id,to_currency,multiplier,divisor,exchange_rate_code,rounding_increment)
		SELECT id,'rial','0.750','31.1034768','USD',100 FROM symbols`); err != nil {
		t.Fatal(err)
	}
	repo := postgres.Repository{DB: pool}
	for _, size := range []int{1, 10, 100} {
		counter.Count.Store(0)
		values, err := repo.GetBySymbolIDs(ctx, append(append([]int64{}, ids[:size]...), ids[0], -1))
		if err != nil || len(values) != size {
			t.Fatalf("set size %d: %d, %v", size, len(values), err)
		}
		queries(t, pool, counter, 1)
	}
	counter.Count.Store(0)
	if got, err := repo.GetBySymbolIDs(ctx, nil); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty set: %+v, %v", got, err)
	}
	queries(t, pool, counter, 0)
	counter.Count.Store(0)
	all, err := repo.GetAll(ctx)
	if err != nil || len(all) != 100 || all[0].SymbolID != ids[0] || all[99].SymbolID != ids[99] {
		t.Fatalf("complete snapshot: %d, %v", len(all), err)
	}
	queries(t, pool, counter, 1)
}

func TestConversionRepositoryCallerTransactionsAndCascade(t *testing.T) {
	ctx, pool, _, ids := fixture(t, 1)
	repo := postgres.Repository{DB: pool}
	abort := errors.New("abort")
	for _, rollback := range []bool{true, false} {
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			owned := postgres.Repository{DB: tx}
			if _, err := owned.Save(ctx, configuration(ids[0])); err != nil {
				return err
			}
			if got, err := owned.GetBySymbolIDs(ctx, ids); err != nil || len(got) != 1 {
				t.Fatalf("transaction read: %+v, %v", got, err)
			}
			if rollback {
				return abort
			}
			return nil
		})
		if rollback && !errors.Is(err, abort) || !rollback && err != nil {
			t.Fatalf("transaction: %v", err)
		}
		got, err := repo.GetBySymbolID(ctx, ids[0])
		if err != nil || rollback && got != nil || !rollback && got == nil {
			t.Fatalf("caller ownership: %+v, %v", got, err)
		}
	}
	if _, err := pool.Exec(ctx, "DELETE FROM assets WHERE code='USD'"); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.GetBySymbolID(ctx, ids[0]); err != nil || got == nil || got.ExchangeRateCode != "USD" {
		t.Fatalf("rate reference must not be a code FK: %+v, %v", got, err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM assets WHERE code='GOLD'"); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.GetBySymbolID(ctx, ids[0]); err != nil || got != nil {
		t.Fatalf("symbol cascade left its conversion: %+v, %v", got, err)
	}
}
