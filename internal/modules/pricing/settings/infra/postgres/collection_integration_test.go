//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	settingsstore "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/infra/postgres"
)

func TestAssetSettingsNativeSetAndScheduleReads(t *testing.T) {
	ctx, pool, counter, ids := fixture(t, 125)
	repo := settingsstore.AssetRepository{DB: pool}
	if _, err := pool.Exec(ctx, `INSERT INTO asset_pricing_settings (asset_id, is_active, interval_ns, aggregation, group_priorities)
		SELECT id, id%2=1, 5000000001, 'median', jsonb_build_array(jsonb_build_object('GroupCode', 'GROUP_' || id, 'Priority', 0))
		FROM assets`); err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 10, 100} {
		counter.Count.Store(0)
		input := append(append([]int64{}, ids[:size]...), ids[0], -1)
		got, err := repo.GetByAssetIDs(ctx, input)
		if err != nil || len(got) != size {
			t.Fatalf("set %d: count=%d, %v", size, len(got), err)
		}
		seen := make(map[int64]bool, size)
		for _, settings := range got {
			if settings.Interval != 5*time.Second+time.Nanosecond || settings.Aggregation != domain.AggregationMedian ||
				settings.IsActive != (settings.AssetID%2 == 1) || seen[settings.AssetID] ||
				len(settings.GroupPriorities) != 1 || settings.GroupPriorities[0].GroupCode != "GROUP_"+strconv.FormatInt(settings.AssetID, 10) || settings.GroupPriorities[0].Priority != 0 {
				t.Fatalf("set lost precision, disabled schedules or uniqueness: %+v", settings)
			}
			seen[settings.AssetID] = true
		}
		for _, id := range ids[:size] {
			if !seen[id] {
				t.Fatalf("set lost asset %d", id)
			}
		}
		queries(t, pool, counter, 1)
	}
	counter.Count.Store(0)
	if got, err := repo.GetByAssetIDs(ctx, nil); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty set: %+v, %v", got, err)
	}
	queries(t, pool, counter, 0)
	counter.Count.Store(0)
	if got, err := repo.GetByAssetIDs(ctx, []int64{-1}); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("missing set: %+v, %v", got, err)
	}
	queries(t, pool, counter, 1)
	counter.Count.Store(0)
	all, err := repo.GetAll(ctx)
	if err != nil || len(all) != 125 {
		t.Fatalf("all settings must not be paginated: count=%d, %v", len(all), err)
	}
	queries(t, pool, counter, 1)
	for i, settings := range all {
		if len(settings.GroupPriorities) != 1 || i > 0 && settings.AssetID <= all[i-1].AssetID {
			t.Fatal("all settings lost asset-ID order")
		}
	}
	// This operation reads configured activity, leaving catalog eligibility to its consumer.
	if _, err := pool.Exec(ctx, "UPDATE assets SET is_active=FALSE"); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	active, err := repo.GetActive(ctx)
	if err != nil || len(active) != 63 {
		t.Fatalf("active schedules: count=%d, %v", len(active), err)
	}
	queries(t, pool, counter, 1)
	for i, settings := range active {
		if !settings.IsActive || len(settings.GroupPriorities) != 1 || i > 0 && settings.AssetID <= active[i-1].AssetID {
			t.Fatalf("active result lost membership/order: %+v", settings)
		}
	}
	if _, err := pool.Exec(ctx, "DELETE FROM assets"); err != nil {
		t.Fatal(err)
	}
	for _, read := range []func(context.Context) ([]domain.AssetSettings, error){repo.GetAll, repo.GetActive} {
		counter.Count.Store(0)
		if got, err := read(ctx); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("empty configuration read: %+v, %v", got, err)
		}
		queries(t, pool, counter, 1)
	}
}

func TestSettingsCancellationAndNativeErrors(t *testing.T) {
	ctx, pool, _, ids := fixture(t, 1)
	global, assets := settingsstore.Repository{DB: pool}, settingsstore.AssetRepository{DB: pool}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, operation := range []func() error{
		func() error { _, err := global.Get(canceled); return err },
		func() error { _, err := global.Save(canceled, domain.Settings{}); return err },
		func() error { _, err := assets.GetByAssetID(canceled, ids[0]); return err },
		func() error { _, err := assets.GetByAssetIDs(canceled, ids); return err },
		func() error { _, err := assets.GetAll(canceled); return err },
		func() error { _, err := assets.GetActive(canceled); return err },
		func() error { _, err := assets.Save(canceled, domain.AssetSettings{AssetID: ids[0]}); return err },
		func() error { _, err := assets.Delete(canceled, ids[0]); return err },
	} {
		if err := operation(); !errors.Is(err, context.Canceled) {
			t.Fatalf("lost cancellation: %v", err)
		}
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE pricing_settings RENAME COLUMN engine_enabled TO unavailable_enabled"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE asset_pricing_settings RENAME COLUMN aggregation TO unavailable_aggregation"); err != nil {
		t.Fatal(err)
	}
	for _, operation := range []func() error{
		func() error { _, err := global.Get(ctx); return err },
		func() error { _, err := global.Save(ctx, domain.Settings{}); return err },
		func() error { _, err := assets.GetByAssetID(ctx, ids[0]); return err },
		func() error { _, err := assets.GetByAssetIDs(ctx, ids); return err },
		func() error { _, err := assets.GetAll(ctx); return err },
		func() error { _, err := assets.GetActive(ctx); return err },
		func() error { _, err := assets.Save(ctx, domain.AssetSettings{AssetID: ids[0]}); return err },
		func() error { _, err := assets.Delete(ctx, ids[0]); return err },
	} {
		var native *pgconn.PgError
		if err := operation(); !errors.As(err, &native) || native.Code != "42703" || errors.Is(err, domain.ErrAssetNotFound) {
			t.Fatalf("native error was hidden or misclassified: %v", err)
		}
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("failure retained a connection")
	}
}
