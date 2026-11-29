//go:build integration

package services_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
)

func TestDerivationServicesCollectionQueryCounts(t *testing.T) {
	ctx, pool, counter := setup(t, 123)
	service := collection(pool)
	inputs := make([]domain.SaveInput, 123)
	codes := make([]string, len(inputs))
	for i := range inputs {
		codes[i] = fmt.Sprintf("A%03d", i+1)
		inputs[i] = domain.SaveInput{AssetCode: codes[i], Configuration: input()}
	}
	for _, size := range []int{1, 10, 100} {
		got, err := service.SaveMany(ctx, inputs[:size])
		if err != nil || len(got) != size {
			t.Fatalf("save size %d: %d, %v", size, len(got), err)
		}
		queries(t, pool, counter, 2)
		for _, value := range got {
			if value.SourceAssetCode != "BASE" || value.Multiplier != input().Multiplier || value.RoundingIncrement != input().RoundingIncrement {
				t.Fatal("collection save changed configuration", value)
			}
		}
		got, err = service.GetByCodes(ctx, append(append([]string{}, codes[:size]...), codes[0], "MISSING"))
		if err != nil || len(got) != size {
			t.Fatalf("read size %d: %d, %v", size, len(got), err)
		}
		queries(t, pool, counter, 1)
		got, err = service.GetBySourceAssetCodes(ctx, []string{"BASE", "BASE", "base"})
		if err != nil || len(got) != size {
			t.Fatalf("source set size %d: %d, %v", size, len(got), err)
		}
		queries(t, pool, counter, 1)
		got, err = service.DeleteMany(ctx, append(append([]string{}, codes[:size]...), codes[0], "MISSING"))
		if err != nil || len(got) != size {
			t.Fatalf("delete size %d: %d, %v", size, len(got), err)
		}
		queries(t, pool, counter, 1)
	}
	if _, err := service.SaveMany(ctx, inputs); err != nil {
		t.Fatal(err)
	}
	queries(t, pool, counter, 2)
	all, err := service.GetAll(ctx)
	if err != nil || len(all) != len(inputs) || all[0].AssetCode != codes[0] || all[len(all)-1].AssetCode != codes[len(codes)-1] {
		t.Fatal("complete ordered snapshot", len(all), err)
	}
	queries(t, pool, counter, 1)
	if got, err := single(pool).GetBySourceAssetCode(ctx, "BASE"); err != nil || !reflect.DeepEqual(got, all) {
		t.Fatal("complete source aggregate", len(got), err)
	}
	queries(t, pool, counter, 1)
	for _, call := range []func() ([]domain.Derivation, error){
		func() ([]domain.Derivation, error) { return service.SaveMany(ctx, nil) },
		func() ([]domain.Derivation, error) { return service.GetByCodes(ctx, nil) },
		func() ([]domain.Derivation, error) { return service.GetBySourceAssetCodes(ctx, nil) },
		func() ([]domain.Derivation, error) { return service.DeleteMany(ctx, nil) },
	} {
		if got, err := call(); err != nil || got == nil || len(got) != 0 {
			t.Fatal("empty set", got, err)
		}
		queries(t, pool, counter, 0)
	}
}

func TestDerivationServicesRejectInvalidCollectionsBeforeWriting(t *testing.T) {
	ctx, pool, counter := setup(t, 2)
	service := collection(pool)
	valid := []domain.SaveInput{{AssetCode: "A001", Configuration: input()}, {AssetCode: "A002", Configuration: input()}}
	saved, err := service.SaveMany(ctx, valid)
	if err != nil {
		t.Fatal(err)
	}
	queries(t, pool, counter, 2)
	for _, test := range []struct {
		name    string
		change  func([]domain.SaveInput)
		want    error
		queries int64
	}{
		{"duplicate destination", func(v []domain.SaveInput) { v[1].AssetCode = "A001" }, domain.ErrInvalidInput, 0},
		{"invalid late factor", func(v []domain.SaveInput) { v[1].Configuration.Divisor = "0" }, domain.ErrInvalidInput, 0},
		{"self reference", func(v []domain.SaveInput) { v[1].Configuration.SourceAssetCode = "A002" }, domain.ErrInvalidInput, 0},
		{"missing destination", func(v []domain.SaveInput) { v[1].AssetCode = "a002" }, domain.ErrAssetNotFound, 1},
		{"missing source", func(v []domain.SaveInput) { v[1].Configuration.SourceAssetCode = "base" }, domain.ErrSourceAssetNotFound, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			attempt := append([]domain.SaveInput{}, valid...)
			attempt[0].Configuration.SourceAssetCode = "OTHER"
			test.change(attempt)
			if _, err := service.SaveMany(ctx, attempt); !errors.Is(err, test.want) {
				t.Fatal("invalid collection accepted", err)
			}
			queries(t, pool, counter, test.queries)
			got, err := service.GetByCodes(ctx, []string{"A001", "A002"})
			if err != nil || len(got) != len(saved) {
				t.Fatal("failed collection changed rows", got, err)
			}
			for _, value := range got {
				if value.SourceAssetCode != "BASE" {
					t.Fatal("failed collection partially replaced settings", value)
				}
			}
			queries(t, pool, counter, 1)
		})
	}
	for _, call := range []func() error{
		func() error { _, err := single(pool).Save(ctx, "A001", domain.Configuration{}); return err },
		func() error { _, err := single(pool).GetByCode(ctx, " "); return err },
		func() error { _, err := single(pool).GetBySourceAssetCode(ctx, ""); return err },
		func() error { _, err := single(pool).Delete(ctx, ""); return err },
		func() error { _, err := service.GetByCodes(ctx, []string{"A001", ""}); return err },
		func() error { _, err := service.GetBySourceAssetCodes(ctx, []string{"BASE", ""}); return err },
		func() error { _, err := service.DeleteMany(ctx, []string{"A001", " "}); return err },
	} {
		if err := call(); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatal("invalid public service input accepted", err)
		}
		queries(t, pool, counter, 0)
	}
}

func TestDerivationServicesPreserveCancellationAndStorageErrors(t *testing.T) {
	ctx, pool, counter := setup(t, 1)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, call := range []func() error{
		func() error { _, err := single(pool).Save(canceled, "A001", input()); return err },
		func() error {
			_, err := collection(pool).SaveMany(canceled, []domain.SaveInput{{AssetCode: "A001", Configuration: input()}})
			return err
		},
		func() error { _, err := single(pool).GetByCode(canceled, "A001"); return err },
		func() error { _, err := collection(pool).GetByCodes(canceled, []string{"A001"}); return err },
		func() error { _, err := single(pool).Delete(canceled, "A001"); return err },
		func() error { _, err := collection(pool).DeleteMany(canceled, []string{"A001"}); return err },
	} {
		if err := call(); !errors.Is(err, context.Canceled) {
			t.Fatal("native cancellation lost", err)
		}
	}
	if _, err := pool.Exec(ctx, "DROP TABLE asset_derivations"); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	for _, call := range []func() error{
		func() error { _, err := single(pool).Save(ctx, "A001", input()); return err },
		func() error {
			_, err := collection(pool).SaveMany(ctx, []domain.SaveInput{{AssetCode: "A001", Configuration: input()}})
			return err
		},
	} {
		var native *pgconn.PgError
		if err := call(); !errors.As(err, &native) || native.Code != "42P01" {
			t.Fatal("native storage cause lost", err)
		}
		queries(t, pool, counter, 2)
	}
}
