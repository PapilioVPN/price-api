//go:build integration

package postgres_test

import (
	"github.com/PapilioVPN/price-api/internal/platform/migrations"
	"github.com/PapilioVPN/price-api/internal/testutil"
	migrationfiles "github.com/PapilioVPN/price-api/migrations/postgres"
	"testing"
)

func TestCandleHypertableMigrationKeepsHistoryAcrossDownAndReapply(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	m, err := migrations.Open(pool, migrationfiles.Files)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if _, err := m.UpTo(ctx, 15); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO asset_candles VALUES(1,60,1800000000000,9007199254740993,9223372036854775807,0,9007199254740995,1800000000001,1800000055000);
	INSERT INTO source_candles VALUES(1,2,60,1800000000000,9007199254740993,9223372036854775807,0,9007199254740995,1800000000001,1800000055000)`); err != nil {
		t.Fatal(err)
	}
	check := func(expectedHypertables int) {
		t.Helper()
		var tables int
		var preserved bool
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM timescaledb_information.hypertables WHERE hypertable_schema=current_schema() AND hypertable_name IN ('asset_candles','source_candles')`).Scan(&tables); err != nil || tables != expectedHypertables {
			t.Fatal("hypertable registration", tables, err)
		}
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM asset_candles WHERE high=9223372036854775807 AND close=9007199254740995) AND EXISTS(SELECT 1 FROM source_candles WHERE symbol_id=2 AND high=9223372036854775807 AND close=9007199254740995)`).Scan(&preserved); err != nil || !preserved {
			t.Fatal("hypertable migration changed history", preserved, err)
		}
	}
	if applied, err := m.UpTo(ctx, 16); err != nil || len(applied) != 1 {
		t.Fatal("hypertable upgrade", applied, err)
	}
	check(2)
	if _, err := m.Down(ctx); err != nil {
		t.Fatal(err)
	}
	check(0)
	if _, err := m.UpTo(ctx, 16); err != nil {
		t.Fatal(err)
	}
	check(2)
}
