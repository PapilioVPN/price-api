//go:build integration

package postgres_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/platform/migrations"
	"github.com/PapilioVPN/price-api/internal/testutil"
	migrationfiles "github.com/PapilioVPN/price-api/migrations/postgres"
)

func TestBubblePricingSettingsMigrationUpgradeAndRollback(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	migrator, err := migrations.Open(pool, migrationfiles.Files)
	if err != nil {
		t.Fatal(err)
	}
	defer migrator.Close()
	if _, err := migrator.UpTo(ctx, 12); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO assets(title,code) VALUES('Gold','GOLD');
		INSERT INTO bubbles(title,code) VALUES('Bubble','GOLD');
		INSERT INTO symbols(asset_id,title,code,currency) SELECT id,'Ounce','XAU','usd' FROM assets;
		INSERT INTO symbol_conversions(symbol_id,to_currency,multiplier,divisor,exchange_rate_code,rounding_increment)
		SELECT id,'rial','0.750','31.1034768','USD',1 FROM symbols`); err != nil {
		t.Fatal(err)
	}
	checkExisting := func() {
		t.Helper()
		var valid bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM bubbles WHERE code='GOLD') AND
			EXISTS(SELECT 1 FROM symbol_conversions c JOIN symbols s ON s.id=c.symbol_id JOIN assets a ON a.id=s.asset_id
			WHERE a.code='GOLD' AND s.code='XAU' AND c.divisor='31.1034768' AND c.exchange_rate_code='USD')`).Scan(&valid); err != nil || !valid {
			t.Fatal("migration changed existing data", valid, err)
		}
	}
	if applied, err := migrator.UpTo(ctx, 13); err != nil || len(applied) != 1 || applied[0].Source.Version != 13 {
		t.Fatal("upgrade", applied, err)
	}
	checkExisting()
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM bubble_pricing_settings").Scan(&count); err != nil || count != 0 {
		t.Fatal("migration seeded settings", count, err)
	}
	insert := `INSERT INTO bubble_pricing_settings(bubble_code,symbol_codes,aggregation,group_priorities)
		VALUES('INDEPENDENT',ARRAY['XAU','other'],'median','[{"GroupCode":"WORLD","Priority":0}]'),
		('independent',ARRAY[]::text[],'custom-policy','[]')`
	if _, err := pool.Exec(ctx, insert); err != nil {
		t.Fatal("independent exact codes or storage-only policy", err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO bubble_pricing_settings SELECT * FROM bubble_pricing_settings WHERE bubble_code='INDEPENDENT'`)
	var native *pgconn.PgError
	if !errors.As(err, &native) || native.Code != "23505" {
		t.Fatal("duplicate identity accepted", err)
	}
	if applied, err := migrator.UpTo(ctx, 13); err != nil || len(applied) != 0 {
		t.Fatal("repeat upgrade", applied, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM bubble_pricing_settings WHERE
		bubble_code='INDEPENDENT' AND symbol_codes=ARRAY['XAU','other'] AND aggregation='median'
		AND group_priorities='[{"GroupCode":"WORLD","Priority":0}]'::jsonb AND created_at IS NOT NULL AND updated_at IS NOT NULL`).Scan(&count); err != nil || count != 1 {
		t.Fatal("repeat migration changed settings", count, err)
	}
	if down, err := migrator.Down(ctx); err != nil || down.Source.Version != 13 {
		t.Fatal("down", down, err)
	}
	checkExisting()
	var name *string
	if err := pool.QueryRow(ctx, "SELECT to_regclass('bubble_pricing_settings')::text").Scan(&name); err != nil || name != nil {
		t.Fatal("down retained table", name, err)
	}
	if applied, err := migrator.UpTo(ctx, 13); err != nil || len(applied) != 1 {
		t.Fatal("reapply", applied, err)
	}
	checkExisting()
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM bubble_pricing_settings").Scan(&count); err != nil || count != 0 {
		t.Fatal("reapply seeded settings", count, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("migration retained connection")
	}
}
