//go:build integration

package postgres_test

import (
	"errors"
	"math"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	"github.com/PapilioVPN/price-api/internal/platform/migrations"
	"github.com/PapilioVPN/price-api/internal/testutil"
	migrationfiles "github.com/PapilioVPN/price-api/migrations/postgres"
)

func TestCandleMigrationUpgradeAndRollback(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	migrator, err := migrations.Open(pool, migrationfiles.Files)
	if err != nil {
		t.Fatal(err)
	}
	defer migrator.Close()
	if _, err := migrator.UpTo(ctx, 14); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO assets(title,code) VALUES('Gold','GOLD');
		INSERT INTO asset_derivations(asset_code,source_asset_code,multiplier,divisor,rounding_increment)
		VALUES('MAZANE','GOLD','4.331802','1',1000)`); err != nil {
		t.Fatal(err)
	}
	checkExisting := func() {
		t.Helper()
		var preserved bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM assets WHERE code='GOLD') AND
			EXISTS(SELECT 1 FROM asset_derivations WHERE asset_code='MAZANE' AND
			source_asset_code='GOLD' AND multiplier='4.331802' AND rounding_increment=1000)`).Scan(&preserved); err != nil || !preserved {
			t.Fatal("candle migration changed existing data", preserved, err)
		}
	}
	if applied, err := migrator.UpTo(ctx, 15); err != nil || len(applied) != 1 || applied[0].Source.Version != 15 {
		t.Fatal("upgrade", applied, err)
	}
	checkExisting()
	for _, query := range []string{"SELECT count(*) FROM asset_candles", "SELECT count(*) FROM source_candles"} {
		var count int
		if err := pool.QueryRow(ctx, query).Scan(&count); err != nil || count != 0 {
			t.Fatal("migration seeded history", count, err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO asset_candles VALUES(1,60,1800000000000,10,15,8,12,1800000000000,1800000055000);
		INSERT INTO source_candles VALUES(1,1,60,1800000000000,10,15,8,12,1800000000000,1800000055000)`); err != nil {
		t.Fatal(err)
	}
	if applied, err := migrator.UpTo(ctx, 15); err != nil || len(applied) != 0 {
		t.Fatal("repeat upgrade", applied, err)
	}
	var retained bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM asset_candles WHERE close=12) AND
		EXISTS(SELECT 1 FROM source_candles WHERE close=12)`).Scan(&retained); err != nil || !retained {
		t.Fatal("repeat migration changed history", retained, err)
	}
	if down, err := migrator.Down(ctx); err != nil || down.Source.Version != 15 {
		t.Fatal("down", down, err)
	}
	checkExisting()
	var removed bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('asset_candles') IS NULL AND
		to_regclass('source_candles') IS NULL`).Scan(&removed); err != nil || !removed {
		t.Fatal("down retained history tables", removed, err)
	}
	if applied, err := migrator.UpTo(ctx, 15); err != nil || len(applied) != 1 {
		t.Fatal("reapply", applied, err)
	}
	checkExisting()
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("migration retained a connection")
	}
}

func TestCandleStorageIdentityPrecisionAndHistoryRetention(t *testing.T) {
	ctx, pool, _ := testutil.Postgres(t)
	var assetID int64
	if err := pool.QueryRow(ctx, `INSERT INTO assets(title,code) VALUES('Gold','GOLD') RETURNING id`).Scan(&assetID); err != nil {
		t.Fatal(err)
	}
	candle := domain.Candle{Timestamp: 1800000000000, IntervalSeconds: 60,
		Open: 9007199254740993, High: math.MaxInt64, Low: 0, Close: math.MaxInt64 - 1,
		FirstSampleAt: 1800000000001, LastSampleAt: 1800000055999}
	const insertAsset = `INSERT INTO asset_candles
		(asset_id,interval_seconds,timestamp,open,high,low,close,first_sample_at,last_sample_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`
	if _, err := pool.Exec(ctx, insertAsset, assetID, candle.IntervalSeconds, candle.Timestamp,
		candle.Open, candle.High, candle.Low, candle.Close, candle.FirstSampleAt, candle.LastSampleAt); err != nil {
		t.Fatal("store int64 candle", err)
	}
	var stored domain.Candle
	if err := pool.QueryRow(ctx, `SELECT timestamp,interval_seconds,open,high,low,close,first_sample_at,last_sample_at
		FROM asset_candles WHERE asset_id=$1`, assetID).Scan(&stored.Timestamp, &stored.IntervalSeconds,
		&stored.Open, &stored.High, &stored.Low, &stored.Close, &stored.FirstSampleAt, &stored.LastSampleAt); err != nil || stored != candle {
		t.Fatal("numeric precision changed", stored, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO source_candles
		VALUES(1,1,60,1800000000000,10,15,8,12,1800000000000,1800000055000)`); err != nil {
		t.Fatal(err)
	}
	// One row per series/bucket, with independent resolutions and source/symbol pairs.
	for _, query := range []string{
		`INSERT INTO asset_candles SELECT * FROM asset_candles`,
		`INSERT INTO source_candles SELECT * FROM source_candles`,
	} {
		_, err := pool.Exec(ctx, query)
		var native *pgconn.PgError
		if !errors.As(err, &native) || native.Code != "23505" {
			t.Fatal("duplicate candle identity accepted", err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO asset_candles
		SELECT asset_id,3600,timestamp,open,high,low,close,first_sample_at,last_sample_at FROM asset_candles;
		INSERT INTO source_candles VALUES
		(1,2,60,1800000000000,20,25,18,22,1800000000000,1800000055000),
		(2,1,60,1800000000000,30,35,28,32,1800000000000,1800000055000),
		(1,1,3600,1800000000000,10,15,8,12,1800000000000,1800000055000)`); err != nil {
		t.Fatal("independent series or resolution collided", err)
	}
	// Re-saving a finalized bucket replaces it without creating another candle.
	if _, err := pool.Exec(ctx, insertAsset+` ON CONFLICT(asset_id,interval_seconds,timestamp)
		DO UPDATE SET close=EXCLUDED.close,last_sample_at=EXCLUDED.last_sample_at`, assetID,
		candle.IntervalSeconds, candle.Timestamp, candle.Open, candle.High, candle.Low,
		int64(9007199254740995), candle.FirstSampleAt, candle.LastSampleAt+1); err != nil {
		t.Fatal("replace existing bucket", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM assets WHERE id=$1`, assetID); err != nil {
		t.Fatal(err)
	}
	var assetCount, sourceCount int
	var updated bool
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM asset_candles),
		(SELECT count(*) FROM source_candles),EXISTS(SELECT 1 FROM asset_candles
		WHERE interval_seconds=60 AND close=9007199254740995 AND last_sample_at=1800000056000)`).Scan(&assetCount, &sourceCount, &updated); err != nil || assetCount != 2 || sourceCount != 4 || !updated {
		t.Fatal("replacement or catalogue deletion changed history", assetCount, sourceCount, updated, err)
	}
}
