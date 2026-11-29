//go:build integration

package postgres_test

import (
	"testing"

	"github.com/PapilioVPN/price-api/internal/platform/migrations"
	"github.com/PapilioVPN/price-api/internal/testutil"
	migrationfiles "github.com/PapilioVPN/price-api/migrations/postgres"
)

func TestPricingSettingsMigrationLifecycle(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	migrator, err := migrations.Open(pool, migrationfiles.Files)
	if err != nil {
		t.Fatal(err)
	}
	defer migrator.Close()
	if _, err := migrator.UpTo(ctx, 9); err != nil {
		t.Fatal(err)
	}
	var assetID, otherID int64
	if err := pool.QueryRow(ctx, "INSERT INTO assets (title, code) VALUES ('Gold', 'GOLD') RETURNING id").Scan(&assetID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO assets (title, code) VALUES ('USD', 'USD') RETURNING id").Scan(&otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO bubbles (title, code) VALUES ('Independent bubble', 'GOLD')"); err != nil {
		t.Fatal(err)
	}
	if applied, err := migrator.UpTo(ctx, 10); err != nil || len(applied) != 1 || applied[0].Source.Version != 10 {
		t.Fatalf("upgrade pricing settings: %+v, %v", applied, err)
	}
	for _, query := range []string{"SELECT count(*) FROM pricing_settings", "SELECT count(*) FROM asset_pricing_settings"} {
		var count int
		if err := pool.QueryRow(ctx, query).Scan(&count); err != nil || count != 0 {
			t.Fatalf("migration must not invent settings: count=%d, %v", count, err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO pricing_settings (id, engine_enabled, engine_interval_ns, max_concurrent_fetches)
		VALUES (1, FALSE, 5000000001, 7)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO asset_pricing_settings (asset_id, is_active, interval_ns, aggregation)
		VALUES ($1, TRUE, 17000000001, 'first_quartile'), ($2, FALSE, 9000000001, 'third_quartile')`, assetID, otherID); err != nil {
		t.Fatal(err)
	}
	if applied, err := migrator.UpTo(ctx, 10); err != nil || len(applied) != 0 {
		t.Fatalf("repeat migration: %+v, %v", applied, err)
	}
	var enabled bool
	var interval int64
	var concurrency int
	if err := pool.QueryRow(ctx, "SELECT engine_enabled, engine_interval_ns, max_concurrent_fetches FROM pricing_settings WHERE id=1").
		Scan(&enabled, &interval, &concurrency); err != nil || enabled || interval != 5000000001 || concurrency != 7 {
		t.Fatalf("migration changed explicit global settings: %v", err)
	}
	var aggregation string
	if err := pool.QueryRow(ctx, "SELECT is_active, interval_ns, aggregation FROM asset_pricing_settings WHERE asset_id=$1", assetID).
		Scan(&enabled, &interval, &aggregation); err != nil || !enabled || interval != 17000000001 || aggregation != "first_quartile" {
		t.Fatalf("migration changed explicit asset settings: %v", err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM assets WHERE id=$1", assetID); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM asset_pricing_settings WHERE asset_id=$1", assetID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("deleted asset left owned settings: %d, %v", count, err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM asset_pricing_settings WHERE asset_id=$1", otherID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("cascade removed unrelated settings: %d, %v", count, err)
	}
	if down, err := migrator.Down(ctx); err != nil || down.Source.Version != 10 {
		t.Fatalf("down pricing settings: %+v, %v", down, err)
	}
	for _, table := range []string{"pricing_settings", "asset_pricing_settings"} {
		var name *string
		if err := pool.QueryRow(ctx, "SELECT to_regclass($1)::text", table).Scan(&name); err != nil || name != nil {
			t.Fatalf("down retained %s: %v", table, err)
		}
	}
	for _, query := range []string{"SELECT count(*) FROM assets WHERE code='USD'", "SELECT count(*) FROM bubbles WHERE code='GOLD'"} {
		if err := pool.QueryRow(ctx, query).Scan(&count); err != nil || count != 1 {
			t.Fatalf("down changed catalog data: %d, %v", count, err)
		}
	}
	if applied, err := migrator.UpTo(ctx, 10); err != nil || len(applied) != 1 {
		t.Fatalf("reapply pricing settings: %+v, %v", applied, err)
	}
	for _, query := range []string{"SELECT count(*) FROM pricing_settings", "SELECT count(*) FROM asset_pricing_settings"} {
		if err := pool.QueryRow(ctx, query).Scan(&count); err != nil || count != 0 {
			t.Fatalf("reapply invented settings: %d, %v", count, err)
		}
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("migration retained a connection")
	}
}
