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

func TestDerivationMigrationUpgradeAndRollback(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	migrator, err := migrations.Open(pool, migrationfiles.Files)
	if err != nil {
		t.Fatal(err)
	}
	defer migrator.Close()
	if _, err := migrator.UpTo(ctx, 13); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO assets(title,code) VALUES('Gold','GOLD');
		INSERT INTO symbols(asset_id,title,code,currency) SELECT id,'Gram','GRAM','rial' FROM assets;
		INSERT INTO symbol_conversions(symbol_id,to_currency,multiplier,divisor,exchange_rate_code,rounding_increment)
		SELECT id,'rial','1','4.331802','',1000 FROM symbols;
		INSERT INTO bubble_pricing_settings(bubble_code,symbol_codes,aggregation,group_priorities)
		VALUES('GOLD',ARRAY['GRAM'],'median','[]')`); err != nil {
		t.Fatal(err)
	}
	checkExisting := func() {
		t.Helper()
		var valid bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM symbol_conversions c
			JOIN symbols s ON s.id=c.symbol_id JOIN assets a ON a.id=s.asset_id
			WHERE a.code='GOLD' AND s.code='GRAM' AND c.divisor='4.331802') AND
			EXISTS(SELECT 1 FROM bubble_pricing_settings WHERE bubble_code='GOLD'
			AND symbol_codes=ARRAY['GRAM'] AND aggregation='median')`).Scan(&valid); err != nil || !valid {
			t.Fatal("migration changed existing data", valid, err)
		}
	}
	if applied, err := migrator.UpTo(ctx, 14); err != nil || len(applied) != 1 || applied[0].Source.Version != 14 {
		t.Fatal("upgrade", applied, err)
	}
	checkExisting()
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM asset_derivations").Scan(&count); err != nil || count != 0 {
		t.Fatal("migration seeded derivations", count, err)
	}
	// Several destinations may share a source. Codes remain exact and independent
	// of catalogue rows; validation belongs to the application layer.
	if _, err := pool.Exec(ctx, `INSERT INTO asset_derivations
		(asset_code,source_asset_code,multiplier,divisor,rounding_increment) VALUES
		('MAZANE','GOLD','4.331802000000000001','1',1000),
		('mazane','GOLD','1','31.103476800000000001',9007199254740993)`); err != nil {
		t.Fatal("store exact configuration", err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO asset_derivations SELECT * FROM asset_derivations WHERE asset_code='MAZANE'`)
	var native *pgconn.PgError
	if !errors.As(err, &native) || native.Code != "23505" {
		t.Fatal("duplicate destination accepted", err)
	}
	if applied, err := migrator.UpTo(ctx, 14); err != nil || len(applied) != 0 {
		t.Fatal("repeat upgrade", applied, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM asset_derivations WHERE source_asset_code='GOLD' AND
		((asset_code='MAZANE' AND multiplier='4.331802000000000001' AND divisor='1' AND rounding_increment=1000) OR
		(asset_code='mazane' AND multiplier='1' AND divisor='31.103476800000000001' AND rounding_increment=9007199254740993))
		AND created_at IS NOT NULL AND updated_at IS NOT NULL`).Scan(&count); err != nil || count != 2 {
		t.Fatal("repeat migration changed exact configuration", count, err)
	}
	if down, err := migrator.Down(ctx); err != nil || down.Source.Version != 14 {
		t.Fatal("down", down, err)
	}
	checkExisting()
	var name *string
	if err := pool.QueryRow(ctx, "SELECT to_regclass('asset_derivations')::text").Scan(&name); err != nil || name != nil {
		t.Fatal("down retained table", name, err)
	}
	if applied, err := migrator.UpTo(ctx, 14); err != nil || len(applied) != 1 {
		t.Fatal("reapply", applied, err)
	}
	checkExisting()
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM asset_derivations").Scan(&count); err != nil || count != 0 {
		t.Fatal("reapply seeded derivations", count, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("migration retained connection")
	}
}
