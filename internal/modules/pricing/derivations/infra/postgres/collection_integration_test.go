//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestDerivationRepositoryCollectionQueryCounts(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	repo := postgres.Repository{DB: pool}
	values := make([]domain.Derivation, 123)
	codes, sources := make([]string, len(values)), make([]string, len(values))
	for i := range values {
		codes[i], sources[i] = fmt.Sprintf("ASSET_%03d", i), fmt.Sprintf("SOURCE_%03d", i)
		values[i] = configuration(codes[i], sources[i])
	}
	for _, size := range []int{1, 10, 100} {
		counter.Count.Store(0)
		saved, err := repo.SaveMany(ctx, values[:size])
		if err != nil || len(saved) != size {
			t.Fatalf("save size %d: %d, %v", size, len(saved), err)
		}
		queries(t, pool, counter, 1)
		counter.Count.Store(0)
		got, err := repo.GetByCodes(ctx, append(append([]string{}, codes[:size]...), codes[0], "MISSING"))
		if err != nil || len(got) != size {
			t.Fatalf("read size %d: %d, %v", size, len(got), err)
		}
		queries(t, pool, counter, 1)
		byCode := make(map[string]domain.Derivation, size)
		for _, value := range saved {
			byCode[value.AssetCode] = value
		}
		for _, value := range got {
			if !reflect.DeepEqual(value, byCode[value.AssetCode]) {
				t.Fatal("set round trip changed configuration", value)
			}
		}
		counter.Count.Store(0)
		got, err = repo.GetBySourceAssetCodes(ctx, append(append([]string{}, sources[:size]...), sources[0], "missing"))
		if err != nil || len(got) != size {
			t.Fatalf("source set size %d: %d, %v", size, len(got), err)
		}
		queries(t, pool, counter, 1)
		counter.Count.Store(0)
		deleted, err := repo.DeleteMany(ctx, append(append([]string{}, codes[:size]...), codes[0], "MISSING"))
		if err != nil || len(deleted) != size {
			t.Fatalf("delete size %d: %d, %v", size, len(deleted), err)
		}
		queries(t, pool, counter, 1)
		for _, value := range deleted {
			if !reflect.DeepEqual(value, byCode[value.AssetCode]) {
				t.Fatal("set delete changed returned configuration", value)
			}
		}
	}
	for i := range values {
		values[i].SourceAssetCode = "BASE"
	}
	if _, err := repo.SaveMany(ctx, values); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	all, err := repo.GetAll(ctx)
	if err != nil || len(all) != len(values) || all[0].AssetCode != codes[0] || all[122].AssetCode != codes[122] {
		t.Fatal("complete ordered snapshot", len(all), err)
	}
	queries(t, pool, counter, 1)
	counter.Count.Store(0)
	if got, err := repo.GetBySourceAssetCode(ctx, "BASE"); err != nil || !reflect.DeepEqual(got, all) {
		t.Fatal("complete ordered source aggregate", len(got), err)
	}
	queries(t, pool, counter, 1)
	counter.Count.Store(0)
	if got, err := repo.GetBySourceAssetCodes(ctx, []string{"BASE", "BASE", "base"}); err != nil || len(got) != len(values) {
		t.Fatal("source set omitted destinations or repeated duplicate source", len(got), err)
	}
	queries(t, pool, counter, 1)
	values[0].SourceAssetCode, values[0].Multiplier, values[0].Divisor, values[0].RoundingIncrement = "OTHER", "1", "31.1034768", 1
	replaced, err := repo.SaveMany(ctx, values[:1])
	if err != nil || len(replaced) != 1 || replaced[0].SourceAssetCode != "OTHER" || replaced[0].Multiplier != "1" ||
		replaced[0].Divisor != "31.1034768" || replaced[0].RoundingIncrement != 1 ||
		!replaced[0].CreatedAt.Equal(all[0].CreatedAt) || !replaced[0].UpdatedAt.After(all[0].UpdatedAt) {
		t.Fatal("set replacement", replaced, err)
	}
	for _, read := range []func() ([]domain.Derivation, error){
		func() ([]domain.Derivation, error) { return repo.GetByCodes(ctx, nil) },
		func() ([]domain.Derivation, error) { return repo.GetBySourceAssetCodes(ctx, nil) },
		func() ([]domain.Derivation, error) { return repo.SaveMany(ctx, nil) },
		func() ([]domain.Derivation, error) { return repo.DeleteMany(ctx, nil) },
	} {
		counter.Count.Store(0)
		if got, err := read(); err != nil || got == nil || len(got) != 0 {
			t.Fatal("empty set", got, err)
		}
		queries(t, pool, counter, 0)
	}
}

func TestDerivationRepositoryNativeFailures(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	repo := postgres.Repository{DB: pool}
	original, err := repo.Save(ctx, configuration("EXISTING", "BASE"))
	if err != nil {
		t.Fatal(err)
	}
	changed := configuration("EXISTING", "OTHER")
	_, err = repo.SaveMany(ctx, []domain.Derivation{configuration("NEW", "BASE"), changed, changed})
	var native *pgconn.PgError
	if !errors.As(err, &native) || native.Code != "21000" {
		t.Fatal("duplicate destinations lost native error", err)
	}
	if got, err := repo.GetAll(ctx); err != nil || len(got) != 1 || !reflect.DeepEqual(got[0], original) {
		t.Fatal("failed statement left partial changes", got, err)
	}
	_, err = repo.SaveMany(ctx, []domain.Derivation{changed, configuration(strings.Repeat("X", 56), "BASE")})
	if !errors.As(err, &native) || native.Code != "22001" {
		t.Fatal("storage failure lost native cause", err)
	}
	if got, err := repo.GetByCode(ctx, "EXISTING"); err != nil || !reflect.DeepEqual(got, &original) {
		t.Fatal("failed set changed existing configuration", got, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, call := range []func() error{
		func() error { _, err := repo.Save(canceled, changed); return err },
		func() error { _, err := repo.SaveMany(canceled, []domain.Derivation{changed}); return err },
		func() error { _, err := repo.GetByCode(canceled, "EXISTING"); return err },
		func() error { _, err := repo.GetByCodes(canceled, []string{"EXISTING"}); return err },
		func() error { _, err := repo.GetBySourceAssetCode(canceled, "BASE"); return err },
		func() error { _, err := repo.GetBySourceAssetCodes(canceled, []string{"BASE"}); return err },
		func() error { _, err := repo.GetAll(canceled); return err },
		func() error { _, err := repo.Delete(canceled, "EXISTING"); return err },
		func() error { _, err := repo.DeleteMany(canceled, []string{"EXISTING"}); return err },
	} {
		if err := call(); !errors.Is(err, context.Canceled) {
			t.Fatal("cancellation lost", err)
		}
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE asset_derivations ALTER COLUMN rounding_increment TYPE text;
		UPDATE asset_derivations SET rounding_increment='invalid'`); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	if _, err := repo.GetByCode(ctx, "EXISTING"); err == nil {
		t.Fatal("single scan failure hidden")
	}
	queries(t, pool, counter, 1)
	counter.Count.Store(0)
	if got, err := repo.GetAll(ctx); err == nil || got != nil {
		t.Fatal("collection scan failure returned partial data", got, err)
	}
	queries(t, pool, counter, 1)
}
