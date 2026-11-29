//go:build integration

package postgres_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	"github.com/PapilioVPN/price-api/internal/platform/migrations"
	"github.com/PapilioVPN/price-api/internal/testutil"
	migrationfiles "github.com/PapilioVPN/price-api/migrations/postgres"
)

func TestAssetGroupPrioritiesUpgradeAndRollback(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	migrator, err := migrations.Open(pool, migrationfiles.Files)
	if err != nil {
		t.Fatal(err)
	}
	defer migrator.Close()
	if _, err := migrator.UpTo(ctx, 10); err != nil {
		t.Fatal(err)
	}
	var assetID int64
	if err := pool.QueryRow(ctx, "INSERT INTO assets (title, code) VALUES ('Gold', 'GOLD') RETURNING id").Scan(&assetID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO asset_pricing_settings (asset_id, is_active, interval_ns, aggregation)
		VALUES ($1, FALSE, 12000000001, 'third_quartile')`, assetID); err != nil {
		t.Fatal(err)
	}
	readExisting := func() domain.AssetSettings {
		t.Helper()
		var settings domain.AssetSettings
		if err := pool.QueryRow(ctx, `SELECT asset_id, is_active, interval_ns, aggregation, created_at, updated_at
			FROM asset_pricing_settings WHERE asset_id=$1`, assetID).
			Scan(&settings.AssetID, &settings.IsActive, &settings.Interval, &settings.Aggregation, &settings.CreatedAt, &settings.UpdatedAt); err != nil {
			t.Fatal(err)
		}
		return settings
	}
	before := readExisting()
	if applied, err := migrator.UpTo(ctx, 11); err != nil || len(applied) != 1 || applied[0].Source.Version != 11 {
		t.Fatalf("upgrade: %+v, %v", applied, err)
	}
	if after := readExisting(); !reflect.DeepEqual(before, after) || after.Interval != 12*time.Second+time.Nanosecond {
		t.Fatalf("upgrade changed existing settings: %+v", after)
	}
	var groups []domain.GroupPriority
	if err := pool.QueryRow(ctx, "SELECT group_priorities FROM asset_pricing_settings WHERE asset_id=$1", assetID).Scan(&groups); err != nil || groups == nil || len(groups) != 0 {
		t.Fatalf("upgrade must select no implicit groups: %+v, %v", groups, err)
	}
	want := []domain.GroupPriority{{GroupCode: "CUSTOM", Priority: 20}, {GroupCode: "WORLD", Priority: 0}}
	if _, err := pool.Exec(ctx, "UPDATE asset_pricing_settings SET group_priorities=$2 WHERE asset_id=$1", assetID, want); err != nil {
		t.Fatal(err)
	}
	if applied, err := migrator.UpTo(ctx, 11); err != nil || len(applied) != 0 {
		t.Fatalf("repeat migration: %+v, %v", applied, err)
	}
	if err := pool.QueryRow(ctx, "SELECT group_priorities FROM asset_pricing_settings WHERE asset_id=$1", assetID).Scan(&groups); err != nil || !reflect.DeepEqual(groups, want) {
		t.Fatalf("repeat migration lost priorities: %+v, %v", groups, err)
	}
	if down, err := migrator.Down(ctx); err != nil || down.Source.Version != 11 {
		t.Fatalf("down: %+v, %v", down, err)
	}
	if after := readExisting(); !reflect.DeepEqual(before, after) {
		t.Fatalf("down removed or changed existing configuration: %+v", after)
	}
	if applied, err := migrator.UpTo(ctx, 11); err != nil || len(applied) != 1 {
		t.Fatalf("reapply: %+v, %v", applied, err)
	}
	if err := pool.QueryRow(ctx, "SELECT group_priorities FROM asset_pricing_settings WHERE asset_id=$1", assetID).Scan(&groups); err != nil || groups == nil || len(groups) != 0 {
		t.Fatalf("reapply must not seed group choices: %+v, %v", groups, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("migration retained a connection")
	}
}
