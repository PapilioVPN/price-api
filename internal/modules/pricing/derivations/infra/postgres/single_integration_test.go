//go:build integration

package postgres_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func configuration(code, source string) domain.Derivation {
	return domain.Derivation{AssetCode: code, SourceAssetCode: source,
		Multiplier: "4.331802000000000001", Divisor: "1", RoundingIncrement: 1000}
}

func queries(t *testing.T, pool *pgxpool.Pool, counter *testutil.QueryCounter, want int64) {
	t.Helper()
	if counter.Count.Load() != want || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("queries=%d want=%d acquired=%d", counter.Count.Load(), want, pool.Stat().AcquiredConns())
	}
}

func TestDerivationRepositorySingleLifecycle(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	repo := postgres.Repository{DB: pool}
	if got, err := repo.GetByCode(ctx, "MAZANE"); err != nil || got != nil {
		t.Fatal("missing configuration", got, err)
	}
	if got, err := repo.Delete(ctx, "MAZANE"); err != nil || got != nil {
		t.Fatal("missing delete", got, err)
	}
	if got, err := repo.GetBySourceAssetCode(ctx, "GOLD"); err != nil || got == nil || len(got) != 0 {
		t.Fatal("missing source destinations", got, err)
	}
	input := configuration("MAZANE", "GOLD")
	input.CreatedAt, input.UpdatedAt = time.Unix(1, 0), time.Unix(2, 0)
	counter.Count.Store(0)
	saved, err := repo.Save(ctx, input)
	if err != nil || saved.AssetCode != input.AssetCode || saved.SourceAssetCode != input.SourceAssetCode ||
		saved.Multiplier != input.Multiplier || saved.Divisor != input.Divisor || saved.RoundingIncrement != 1000 ||
		saved.CreatedAt.IsZero() || saved.CreatedAt.Equal(input.CreatedAt) || saved.UpdatedAt.Equal(input.UpdatedAt) {
		t.Fatal("exact configuration or storage timestamps", saved, err)
	}
	queries(t, pool, counter, 1)
	counter.Count.Store(0)
	if got, err := repo.GetByCode(ctx, input.AssetCode); err != nil || !reflect.DeepEqual(got, &saved) {
		t.Fatal("single read", got, err)
	}
	queries(t, pool, counter, 1)
	if got, err := repo.GetByCode(ctx, "mazane"); err != nil || got != nil {
		t.Fatal("case folded identity", got, err)
	}
	if _, err := repo.Save(ctx, configuration("mazane", "GOLD")); err != nil {
		t.Fatal(err)
	}
	input.SourceAssetCode, input.Multiplier, input.Divisor, input.RoundingIncrement = "gold", "1", "31.103476800000000001", 9007199254740993
	counter.Count.Store(0)
	replaced, err := repo.Save(ctx, input)
	if err != nil || replaced.SourceAssetCode != "gold" || replaced.Multiplier != "1" || replaced.Divisor != input.Divisor ||
		replaced.RoundingIncrement != input.RoundingIncrement || !replaced.CreatedAt.Equal(saved.CreatedAt) || !replaced.UpdatedAt.After(saved.UpdatedAt) {
		t.Fatal("full replacement", replaced, err)
	}
	queries(t, pool, counter, 1)
	counter.Count.Store(0)
	if got, err := repo.GetBySourceAssetCode(ctx, "GOLD"); err != nil || len(got) != 1 || got[0].AssetCode != "mazane" {
		t.Fatal("old source membership or exact source code", got, err)
	}
	queries(t, pool, counter, 1)
	// Configuration deletion must leave independent catalog definitions intact.
	if _, err := pool.Exec(ctx, `INSERT INTO assets(title,code) VALUES ('Destination','MAZANE'),('Source','gold')`); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	if got, err := repo.Delete(ctx, input.AssetCode); err != nil || !reflect.DeepEqual(got, &replaced) {
		t.Fatal("delete result", got, err)
	}
	queries(t, pool, counter, 1)
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM assets").Scan(&count); err != nil || count != 2 {
		t.Fatal("configuration delete touched catalog", count, err)
	}
	if got, err := repo.GetAll(ctx); err != nil || len(got) != 1 || got[0].AssetCode != "mazane" {
		t.Fatal("delete touched sibling configuration", got, err)
	}
}

func TestDerivationRepositoryCallerTransactions(t *testing.T) {
	ctx, pool, _ := testutil.Postgres(t)
	repo := postgres.Repository{DB: pool}
	abort := errors.New("caller rollback")
	for _, rollback := range []bool{true, false} {
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			owned := postgres.Repository{DB: tx}
			if _, err := owned.Save(ctx, configuration("ONE", "BASE")); err != nil {
				return err
			}
			if _, err := owned.SaveMany(ctx, []domain.Derivation{configuration("TWO", "BASE"), configuration("THREE", "BASE")}); err != nil {
				return err
			}
			if got, err := owned.Delete(ctx, "THREE"); err != nil || got == nil {
				t.Fatal("transaction single delete", got, err)
			}
			if got, err := owned.DeleteMany(ctx, []string{"TWO"}); err != nil || len(got) != 1 {
				t.Fatal("transaction set delete", got, err)
			}
			if got, err := owned.GetAll(ctx); err != nil || len(got) != 1 || got[0].AssetCode != "ONE" {
				t.Fatal("transaction read", got, err)
			}
			if rollback {
				return abort
			}
			return nil
		})
		if rollback && !errors.Is(err, abort) || !rollback && err != nil {
			t.Fatal("caller transaction", err)
		}
		got, err := repo.GetByCode(ctx, "ONE")
		if err != nil || rollback && got != nil || !rollback && got == nil {
			t.Fatal("caller ownership", got, err)
		}
	}
}
