//go:build integration

package services_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	assetstore "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func single(db postgres.DB) services.Single {
	return services.Single{Repository: postgres.Repository{DB: db}, Assets: assetstore.Repository{DB: db}}
}

func collection(db postgres.DB) services.Collection {
	return services.Collection{Repository: postgres.Repository{DB: db}, Assets: assetstore.Repository{DB: db}}
}

func setup(t *testing.T, size int) (context.Context, *pgxpool.Pool, *testutil.QueryCounter) {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	if _, err := pool.Exec(ctx, `INSERT INTO assets(title,code,is_active)
		SELECT 'Destination','A'||lpad(n::text,3,'0'),FALSE FROM generate_series(1,$1::int) n`, size); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO assets(title,code,is_active) VALUES('Base','BASE',FALSE),('Other','OTHER',TRUE)`); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	return ctx, pool, counter
}

func input() domain.Configuration {
	return domain.Configuration{SourceAssetCode: "BASE", Multiplier: "4.331802000000000001", Divisor: "1", RoundingIncrement: 1000}
}

func queries(t *testing.T, pool *pgxpool.Pool, counter *testutil.QueryCounter, want int64) {
	t.Helper()
	if counter.Count.Load() != want || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("queries=%d want=%d acquired=%d", counter.Count.Load(), want, pool.Stat().AcquiredConns())
	}
	counter.Count.Store(0)
}

func TestDerivationServicesSingleLifecycleAndReferences(t *testing.T) {
	ctx, pool, counter := setup(t, 1)
	service := single(pool)
	saved, err := service.Save(ctx, "A001", input())
	if err != nil || saved.Multiplier != input().Multiplier || saved.SourceAssetCode != "BASE" || saved.CreatedAt.IsZero() {
		t.Fatal("save excluded inactive references or changed configuration", saved, err)
	}
	queries(t, pool, counter, 2)
	for _, test := range []struct {
		code, source string
		want         error
	}{
		{"a001", "BASE", domain.ErrAssetNotFound},
		{"A001", "base", domain.ErrSourceAssetNotFound},
	} {
		value := input()
		value.SourceAssetCode = test.source
		if _, err := service.Save(ctx, test.code, value); !errors.Is(err, test.want) {
			t.Fatal("missing exact reference accepted", err)
		}
		queries(t, pool, counter, 1)
		if got, err := service.GetByCode(ctx, "A001"); err != nil || !reflect.DeepEqual(got, saved) {
			t.Fatal("failed replacement changed configuration", got, err)
		}
		queries(t, pool, counter, 1)
	}
	changed := input()
	changed.SourceAssetCode, changed.Multiplier, changed.Divisor, changed.RoundingIncrement = "OTHER", "1", "31.1034768", 1
	replaced, err := service.Save(ctx, "A001", changed)
	if err != nil || replaced.SourceAssetCode != "OTHER" || replaced.Multiplier != "1" || replaced.Divisor != changed.Divisor ||
		replaced.RoundingIncrement != 1 || !replaced.CreatedAt.Equal(saved.CreatedAt) {
		t.Fatal("full replacement", replaced, err)
	}
	queries(t, pool, counter, 2)
	// Independent settings remain inspectable and removable after catalog deletion.
	if _, err := pool.Exec(ctx, "DELETE FROM assets"); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	if got, err := service.GetByCode(ctx, "A001"); err != nil || !reflect.DeepEqual(got, replaced) {
		t.Fatal("independent read", got, err)
	}
	queries(t, pool, counter, 1)
	if got, err := service.GetBySourceAssetCode(ctx, "OTHER"); err != nil || len(got) != 1 || !reflect.DeepEqual(got[0], replaced) {
		t.Fatal("independent source read", got, err)
	}
	queries(t, pool, counter, 1)
	if got, err := service.Delete(ctx, "A001"); err != nil || !reflect.DeepEqual(got, replaced) {
		t.Fatal("delete", got, err)
	}
	queries(t, pool, counter, 1)
	if _, err := service.GetByCode(ctx, "A001"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("missing configuration", err)
	}
	queries(t, pool, counter, 1)
	if _, err := service.Delete(ctx, "A001"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("missing delete", err)
	}
	queries(t, pool, counter, 1)
}

func TestDerivationServicesCallerTransactions(t *testing.T) {
	ctx, pool, _ := setup(t, 3)
	abort := errors.New("caller rollback")
	for _, rollback := range []bool{true, false} {
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if _, err := single(tx).Save(ctx, "A001", input()); err != nil {
				return err
			}
			if _, err := collection(tx).SaveMany(ctx, []domain.SaveInput{{AssetCode: "A002", Configuration: input()}, {AssetCode: "A003", Configuration: input()}}); err != nil {
				return err
			}
			if rollback {
				return abort
			}
			return nil
		})
		if rollback && !errors.Is(err, abort) || !rollback && err != nil {
			t.Fatal("caller transaction", err)
		}
		got, err := collection(pool).GetAll(ctx)
		if err != nil || rollback && len(got) != 0 || !rollback && len(got) != 3 {
			t.Fatal("service completed caller transaction", got, err)
		}
	}
}
