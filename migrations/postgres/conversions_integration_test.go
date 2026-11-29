//go:build integration

package postgres_test

import (
	"testing"

	"github.com/PapilioVPN/price-api/internal/platform/migrations"
	"github.com/PapilioVPN/price-api/internal/testutil"
	migrationfiles "github.com/PapilioVPN/price-api/migrations/postgres"
)

func TestConversionMigrationUpgradeRollbackAndSymbolOwnership(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	migrator, err := migrations.Open(pool, migrationfiles.Files)
	if err != nil {
		t.Fatal(err)
	}
	defer migrator.Close()
	if _, err := migrator.UpTo(ctx, 11); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO assets (title,code) VALUES ('Gold','GOLD');
		INSERT INTO symbols (asset_id,title,code,currency) SELECT id,'Ounce','XAU','usd' FROM assets;
		INSERT INTO pricing_settings (id,engine_enabled,engine_interval_ns,max_concurrent_fetches) VALUES (1,FALSE,5000000000,8)`); err != nil {
		t.Fatal(err)
	}
	checkExisting := func() {
		t.Helper()
		var valid bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM symbols s JOIN assets a ON a.id=s.asset_id
			WHERE s.code='XAU' AND s.currency='usd' AND a.code='GOLD') AND
			EXISTS(SELECT 1 FROM pricing_settings WHERE id=1 AND NOT engine_enabled AND engine_interval_ns=5000000000)`).Scan(&valid); err != nil || !valid {
			t.Fatalf("migration changed existing data: %v, %v", valid, err)
		}
	}
	if applied, err := migrator.UpTo(ctx, 12); err != nil || len(applied) != 1 || applied[0].Source.Version != 12 {
		t.Fatalf("upgrade: %+v, %v", applied, err)
	}
	checkExisting()
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM symbol_conversions").Scan(&count); err != nil || count != 0 {
		t.Fatalf("migration seeded implicit conversions: %d, %v", count, err)
	}
	insert := `INSERT INTO symbol_conversions (symbol_id,to_currency,multiplier,divisor,exchange_rate_code,rounding_increment)
		SELECT id,'rial','0.750','31.1034768','USD',100 FROM symbols`
	if _, err := pool.Exec(ctx, insert); err != nil {
		t.Fatal(err)
	}
	if applied, err := migrator.UpTo(ctx, 12); err != nil || len(applied) != 0 {
		t.Fatalf("repeat upgrade: %+v, %v", applied, err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM symbol_conversions WHERE divisor='31.1034768' AND exchange_rate_code='USD'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("repeat lost exact configuration: %d, %v", count, err)
	}
	if down, err := migrator.Down(ctx); err != nil || down.Source.Version != 12 {
		t.Fatalf("down: %+v, %v", down, err)
	}
	checkExisting()
	if _, err := migrator.UpTo(ctx, 12); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, insert); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM assets WHERE code='GOLD'"); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM symbol_conversions").Scan(&count); err != nil || count != 0 {
		t.Fatalf("owner cascade: %d, %v", count, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("migration retained a connection")
	}
}
