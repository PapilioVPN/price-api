//go:build integration

package services_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	settingspg "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/infra/postgres"
	groupspg "github.com/PapilioVPN/price-api/internal/modules/sources/groups/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func fixture(t *testing.T, size int) (context.Context, *pgxpool.Pool, *testutil.QueryCounter, []int64, []string) {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	rows, err := pool.Query(ctx, `INSERT INTO assets (title, code)
		SELECT 'Asset ' || n, 'ASSET_' || n FROM generate_series(1,$1::int) n RETURNING id`, size)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	rows, err = pool.Query(ctx, `INSERT INTO source_groups (title, code, is_active)
		SELECT 'Group ' || n, 'GROUP_' || n, n%2=0 FROM generate_series(1,$1::int) n RETURNING code`, size)
	if err != nil {
		t.Fatal(err)
	}
	codes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	return ctx, pool, counter, ids, codes
}

func queries(t *testing.T, pool *pgxpool.Pool, counter *testutil.QueryCounter, want int64) {
	t.Helper()
	if counter.Count.Load() != want || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("queries=%d want=%d acquired=%d", counter.Count.Load(), want, pool.Stat().AcquiredConns())
	}
}

func assetInput(codes []string) domain.AssetConfiguration {
	input := domain.AssetConfiguration{IsActive: true, Interval: 5 * time.Second, Aggregation: domain.AggregationMedian}
	for i, code := range codes {
		input.GroupPriorities = append(input.GroupPriorities, domain.GroupPriority{GroupCode: code, Priority: int32(i % 2)})
	}
	return input
}

func TestGlobalSettingsServiceLifecycle(t *testing.T) {
	ctx, pool, counter, _, _ := fixture(t, 1)
	service := services.Single{Repository: settingspg.Repository{DB: pool}}
	if _, err := service.Get(ctx); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing global settings: %v", err)
	}
	queries(t, pool, counter, 1)
	input := domain.Configuration{EngineEnabled: false, EngineInterval: 5 * time.Second, MaxConcurrentFetches: 7}
	counter.Count.Store(0)
	saved, err := service.Save(ctx, input)
	if err != nil || saved.EngineEnabled || saved.EngineInterval != input.EngineInterval || saved.MaxConcurrentFetches != input.MaxConcurrentFetches {
		t.Fatalf("save changed explicit configuration: %+v, %v", saved, err)
	}
	queries(t, pool, counter, 1)
	input.EngineEnabled, input.EngineInterval = true, 11*time.Second
	counter.Count.Store(0)
	replaced, err := service.Save(ctx, input)
	if err != nil || !replaced.EngineEnabled || replaced.EngineInterval != 11*time.Second || !replaced.CreatedAt.Equal(saved.CreatedAt) {
		t.Fatalf("replace: %+v, %v", replaced, err)
	}
	queries(t, pool, counter, 1)
	counter.Count.Store(0)
	if got, err := service.Get(ctx); err != nil || !reflect.DeepEqual(got, replaced) {
		t.Fatalf("get: %+v, %v", got, err)
	}
	queries(t, pool, counter, 1)
}

func TestAssetSettingsServiceLifecycleAndGroupSetLookup(t *testing.T) {
	ctx, pool, counter, ids, codes := fixture(t, 100)
	service := services.AssetSingle{Repository: settingspg.AssetRepository{DB: pool}, Groups: groupspg.Repository{DB: pool}}
	for _, size := range []int{1, 10, 100} {
		input := assetInput(codes[:size])
		input.IsActive = false
		counter.Count.Store(0)
		saved, err := service.Save(ctx, ids[0], input)
		if err != nil || saved.IsActive || !reflect.DeepEqual(saved.GroupPriorities, input.GroupPriorities) {
			t.Fatalf("group count %d lost order, priorities or inactive definitions: %+v, %v", size, saved, err)
		}
		queries(t, pool, counter, 2)
		counter.Count.Store(0)
		if got, err := service.GetByAssetID(ctx, ids[0]); err != nil || !reflect.DeepEqual(got, saved) {
			t.Fatalf("single read: %+v, %v", got, err)
		}
		queries(t, pool, counter, 1)
	}
	// A missing exact code rejects the replacement before any write.
	before, err := service.GetByAssetID(ctx, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	bad := assetInput([]string{codes[0] + " "})
	counter.Count.Store(0)
	if _, err := service.Save(ctx, ids[0], bad); !errors.Is(err, domain.ErrGroupNotFound) {
		t.Fatalf("missing exact group: %v", err)
	}
	queries(t, pool, counter, 1)
	if after, err := service.GetByAssetID(ctx, ids[0]); err != nil || !reflect.DeepEqual(after, before) {
		t.Fatalf("failed replacement changed settings: %+v, %v", after, err)
	}
	counter.Count.Store(0)
	_, err = service.Save(ctx, -999, assetInput(codes[:1]))
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("invalid owner: %v", err)
	}
	queries(t, pool, counter, 0)
	counter.Count.Store(0)
	_, err = service.Save(ctx, 999999, assetInput(codes[:1]))
	var native *pgconn.PgError
	if !errors.Is(err, domain.ErrAssetNotFound) || !errors.As(err, &native) || native.Code != "23503" {
		t.Fatalf("missing owner lost native cause: %v", err)
	}
	queries(t, pool, counter, 2)
	// Empty selection clears groups and skips the lookup entirely.
	counter.Count.Store(0)
	cleared, err := service.Save(ctx, ids[0], assetInput(nil))
	if err != nil || cleared.GroupPriorities == nil || len(cleared.GroupPriorities) != 0 {
		t.Fatalf("clear groups: %+v, %v", cleared, err)
	}
	queries(t, pool, counter, 1)
	counter.Count.Store(0)
	if deleted, err := service.Delete(ctx, ids[0]); err != nil || !reflect.DeepEqual(deleted, cleared) {
		t.Fatalf("delete: %+v, %v", deleted, err)
	}
	queries(t, pool, counter, 1)
	for _, operation := range []func() error{
		func() error { _, err := service.GetByAssetID(ctx, ids[0]); return err },
		func() error { _, err := service.Delete(ctx, ids[0]); return err },
	} {
		counter.Count.Store(0)
		if err := operation(); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("required settings: %v", err)
		}
		queries(t, pool, counter, 1)
	}
}

func TestSettingsServiceTransactionsCancellationAndNativeErrors(t *testing.T) {
	ctx, pool, _, ids, codes := fixture(t, 1)
	global := services.Single{Repository: settingspg.Repository{DB: pool}}
	assets := services.AssetSingle{Repository: settingspg.AssetRepository{DB: pool}, Groups: groupspg.Repository{DB: pool}}
	input := domain.Configuration{EngineEnabled: true, EngineInterval: 5 * time.Second, MaxConcurrentFetches: 4}
	abort := errors.New("rollback pricing settings")
	for _, rollback := range []bool{true, false} {
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			ownedGlobal := services.Single{Repository: settingspg.Repository{DB: tx}}
			ownedAssets := services.AssetSingle{Repository: settingspg.AssetRepository{DB: tx}, Groups: groupspg.Repository{DB: tx}}
			if _, err := ownedGlobal.Save(ctx, input); err != nil {
				return err
			}
			if _, err := ownedAssets.Save(ctx, ids[0], assetInput(codes)); err != nil {
				return err
			}
			if rollback {
				return abort
			}
			return nil
		})
		if rollback && !errors.Is(err, abort) || !rollback && err != nil {
			t.Fatalf("transaction: %v", err)
		}
		_, gerr := global.Get(ctx)
		_, aerr := assets.GetByAssetID(ctx, ids[0])
		if rollback && (!errors.Is(gerr, domain.ErrNotFound) || !errors.Is(aerr, domain.ErrNotFound)) || !rollback && (gerr != nil || aerr != nil) {
			t.Fatalf("transaction completion changed: %v, %v", gerr, aerr)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, operation := range []func() error{
		func() error { _, err := global.Get(canceled); return err },
		func() error { _, err := global.Save(canceled, input); return err },
		func() error { _, err := assets.Save(canceled, ids[0], assetInput(codes)); return err },
		func() error { _, err := assets.Save(canceled, ids[0], assetInput(nil)); return err },
		func() error { _, err := assets.GetByAssetID(canceled, ids[0]); return err },
		func() error { _, err := assets.Delete(canceled, ids[0]); return err },
	} {
		if err := operation(); !errors.Is(err, context.Canceled) {
			t.Fatalf("native cancellation hidden: %v", err)
		}
	}
	before, err := assets.GetByAssetID(ctx, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE source_groups RENAME COLUMN code TO unavailable_code"); err != nil {
		t.Fatal(err)
	}
	_, err = assets.Save(ctx, ids[0], assetInput(codes))
	var native *pgconn.PgError
	if !errors.As(err, &native) || native.Code != "42703" || errors.Is(err, domain.ErrGroupNotFound) {
		t.Fatalf("group lookup failure hidden or misclassified: %v", err)
	}
	if after, err := assets.GetByAssetID(ctx, ids[0]); err != nil || !reflect.DeepEqual(after, before) {
		t.Fatalf("failed/canceled operation changed settings: %+v, %v", after, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("service retained a connection")
	}
}
