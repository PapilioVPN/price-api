//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	settingsstore "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func fixture(t *testing.T, size int) (context.Context, *pgxpool.Pool, *testutil.QueryCounter, []int64) {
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
	counter.Count.Store(0)
	return ctx, pool, counter, ids
}

func queries(t *testing.T, pool *pgxpool.Pool, counter *testutil.QueryCounter, want int64) {
	t.Helper()
	if counter.Count.Load() != want || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("queries=%d want=%d acquired=%d", counter.Count.Load(), want, pool.Stat().AcquiredConns())
	}
}

func TestGlobalSettingsLifecycle(t *testing.T) {
	ctx, pool, counter, _ := fixture(t, 1)
	repo := settingsstore.Repository{DB: pool}
	if got, err := repo.Get(ctx); err != nil || got != nil {
		t.Fatalf("missing settings must not invent defaults: %+v, %v", got, err)
	}
	queries(t, pool, counter, 1)
	input := domain.Settings{EngineEnabled: true, EngineInterval: 5*time.Second + 123*time.Nanosecond, MaxConcurrentFetches: 12,
		CreatedAt: time.Unix(1, 0), UpdatedAt: time.Unix(1, 0)}
	counter.Count.Store(0)
	saved, err := repo.Save(ctx, input)
	if err != nil || saved.CreatedAt.IsZero() || saved.CreatedAt.Equal(input.CreatedAt) || !saved.CreatedAt.Equal(saved.UpdatedAt) {
		t.Fatalf("save timestamps: %+v, %v", saved, err)
	}
	queries(t, pool, counter, 1)
	input.CreatedAt, input.UpdatedAt = saved.CreatedAt, saved.UpdatedAt
	if !reflect.DeepEqual(saved, input) {
		t.Fatalf("save lost interval precision or values: %+v", saved)
	}
	counter.Count.Store(0)
	if got, err := repo.Get(ctx); err != nil || !reflect.DeepEqual(got, &saved) {
		t.Fatalf("read: %+v, %v", got, err)
	}
	queries(t, pool, counter, 1)
	input.EngineEnabled, input.EngineInterval, input.MaxConcurrentFetches = false, 0, 0
	counter.Count.Store(0)
	replaced, err := repo.Save(ctx, input)
	if err != nil || !replaced.CreatedAt.Equal(saved.CreatedAt) || !replaced.UpdatedAt.After(saved.UpdatedAt) ||
		replaced.EngineEnabled || replaced.EngineInterval != 0 || replaced.MaxConcurrentFetches != 0 {
		t.Fatalf("replace lost explicit false/zero or creation time: %+v, %v", replaced, err)
	}
	queries(t, pool, counter, 1)
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM pricing_settings").Scan(&count); err != nil || count != 1 {
		t.Fatalf("save must replace the singleton: count=%d, %v", count, err)
	}
}

func TestAssetSettingsLifecycle(t *testing.T) {
	ctx, pool, counter, ids := fixture(t, 2)
	repo := settingsstore.AssetRepository{DB: pool}
	if got, err := repo.GetByAssetID(ctx, ids[0]); err != nil || got != nil {
		t.Fatalf("absent configuration: %+v, %v", got, err)
	}
	input := domain.AssetSettings{AssetID: ids[0], IsActive: true, Interval: 17*time.Second + time.Nanosecond,
		Aggregation: domain.AggregationFirstQuartile, CreatedAt: time.Unix(1, 0),
		GroupPriorities: []domain.GroupPriority{{GroupCode: "CUSTOM/LOCAL", Priority: 20}, {GroupCode: "جهانی", Priority: 0}}}
	counter.Count.Store(0)
	saved, err := repo.Save(ctx, input)
	if err != nil || saved.CreatedAt.IsZero() || saved.CreatedAt.Equal(input.CreatedAt) || !saved.CreatedAt.Equal(saved.UpdatedAt) {
		t.Fatalf("asset save timestamps: %+v, %v", saved, err)
	}
	queries(t, pool, counter, 1)
	input.CreatedAt, input.UpdatedAt = saved.CreatedAt, saved.UpdatedAt
	if !reflect.DeepEqual(saved, input) {
		t.Fatalf("asset save lost precision or aggregation: %+v", saved)
	}
	input.IsActive, input.Interval, input.Aggregation = false, 0, domain.AggregationThirdQuartile
	input.GroupPriorities = []domain.GroupPriority{{GroupCode: "جهانی", Priority: 0}}
	counter.Count.Store(0)
	replaced, err := repo.Save(ctx, input)
	if err != nil || replaced.IsActive || replaced.Interval != 0 || replaced.Aggregation != domain.AggregationThirdQuartile ||
		!replaced.CreatedAt.Equal(saved.CreatedAt) || !replaced.UpdatedAt.After(saved.UpdatedAt) || !reflect.DeepEqual(replaced.GroupPriorities, input.GroupPriorities) {
		t.Fatalf("asset replace lost configuration: %+v, %v", replaced, err)
	}
	queries(t, pool, counter, 1)
	// Clearing the list selects no groups; it must not merge old entries or infer defaults.
	input.GroupPriorities = nil
	counter.Count.Store(0)
	cleared, err := repo.Save(ctx, input)
	if err != nil || cleared.GroupPriorities == nil || len(cleared.GroupPriorities) != 0 {
		t.Fatalf("clearing group priorities: %+v, %v", cleared, err)
	}
	queries(t, pool, counter, 1)
	replaced = cleared
	counter.Count.Store(0)
	if got, err := repo.GetByAssetID(ctx, ids[0]); err != nil || !reflect.DeepEqual(got, &replaced) {
		t.Fatalf("read disabled schedule: %+v, %v", got, err)
	}
	queries(t, pool, counter, 1)
	counter.Count.Store(0)
	if deleted, err := repo.Delete(ctx, ids[0]); err != nil || !reflect.DeepEqual(deleted, &replaced) {
		t.Fatalf("delete: %+v, %v", deleted, err)
	}
	queries(t, pool, counter, 1)
	for _, operation := range []func() (*domain.AssetSettings, error){
		func() (*domain.AssetSettings, error) { return repo.GetByAssetID(ctx, ids[0]) },
		func() (*domain.AssetSettings, error) { return repo.Delete(ctx, ids[0]) },
	} {
		counter.Count.Store(0)
		if got, err := operation(); err != nil || got != nil {
			t.Fatalf("absent settings: %+v, %v", got, err)
		}
		queries(t, pool, counter, 1)
	}
	_, err = repo.Save(ctx, domain.AssetSettings{AssetID: -1, Aggregation: domain.AggregationMean})
	var native *pgconn.PgError
	if !errors.Is(err, domain.ErrAssetNotFound) || !errors.As(err, &native) || native.Code != "23503" {
		t.Fatalf("missing asset must retain native cause: %v", err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM assets").Scan(&count); err != nil || count != 2 {
		t.Fatalf("settings mutation changed catalog assets: count=%d, %v", count, err)
	}
}

func TestSettingsShareCallerTransaction(t *testing.T) {
	ctx, pool, _, ids := fixture(t, 1)
	global, assets := settingsstore.Repository{DB: pool}, settingsstore.AssetRepository{DB: pool}
	abort := errors.New("abort configuration update")
	for _, rollback := range []bool{true, false} {
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			ownedGlobal, ownedAssets := settingsstore.Repository{DB: tx}, settingsstore.AssetRepository{DB: tx}
			if _, err := ownedGlobal.Save(ctx, domain.Settings{EngineEnabled: true, EngineInterval: 5 * time.Second, MaxConcurrentFetches: 8}); err != nil {
				return err
			}
			if _, err := ownedAssets.Save(ctx, domain.AssetSettings{AssetID: ids[0], IsActive: true, Interval: 10 * time.Second,
				Aggregation: domain.AggregationMedian, GroupPriorities: []domain.GroupPriority{{GroupCode: "SELECTED", Priority: 0}}}); err != nil {
				return err
			}
			if got, err := ownedGlobal.Get(ctx); err != nil || got == nil || !got.EngineEnabled {
				t.Fatalf("transaction cannot read global settings: %+v, %v", got, err)
			}
			if got, err := ownedAssets.GetByAssetIDs(ctx, ids); err != nil || len(got) != 1 || got[0].Aggregation != domain.AggregationMedian ||
				len(got[0].GroupPriorities) != 1 || got[0].GroupPriorities[0].GroupCode != "SELECTED" {
				t.Fatalf("transaction cannot read asset settings: %+v, %v", got, err)
			}
			if rollback {
				return abort
			}
			return nil
		})
		if rollback && !errors.Is(err, abort) || !rollback && err != nil {
			t.Fatalf("transaction outcome: %v", err)
		}
		g, gerr := global.Get(ctx)
		a, aerr := assets.GetByAssetID(ctx, ids[0])
		if gerr != nil || aerr != nil || rollback && (g != nil || a != nil) ||
			!rollback && (g == nil || a == nil || len(a.GroupPriorities) != 1 || a.GroupPriorities[0].GroupCode != "SELECTED") {
			t.Fatalf("repository changed transaction ownership: global=%+v asset=%+v errors=%v %v", g, a, gerr, aerr)
		}
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("transaction retained a connection")
	}
}
