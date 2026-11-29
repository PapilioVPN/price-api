//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func fixture(t *testing.T) (context.Context, *pgxpool.Pool, *testutil.QueryCounter, postgres.Repository) {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	_, err := pool.Exec(ctx, `
 INSERT INTO source_groups (title,code) VALUES ('Group','main');
 INSERT INTO providers (group_id,title,code) SELECT id,'Provider','provider' FROM source_groups;
 INSERT INTO fetchers (provider_id,title,code,request,poll_interval_ns) SELECT id,'Request','fetcher','{}',1 FROM providers;
 INSERT INTO assets (title,code) SELECT 'Asset','asset-'||n FROM generate_series(1,100) n;
 INSERT INTO asset_pricing_settings (asset_id,is_active,interval_ns,aggregation,group_priorities)
 SELECT id,true,5000000000,'mean','[{"GroupCode":"main","Priority":7}]' FROM assets;
 INSERT INTO symbols (asset_id,title,code,currency) SELECT id,'Symbol','symbol-'||id,'usd' FROM assets;
 INSERT INTO symbol_conversions (symbol_id,to_currency,multiplier,divisor,exchange_rate_code,rounding_increment)
 SELECT id,'rial','0.750','31.1034768','dollar',100 FROM symbols;
 INSERT INTO extractors (fetcher_id,symbol_id,title,code,format,fields)
 SELECT f.id,s.id,'Mapping','extractor-'||s.id,'json','{}' FROM symbols s CROSS JOIN fetchers f;
 `)
	if err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	return ctx, pool, counter, postgres.Repository{DB: pool}
}

func assertQueries(t *testing.T, pool *pgxpool.Pool, c *testutil.QueryCounter, n int64) {
	t.Helper()
	if c.Count.Load() != n || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("queries=%d want=%d acquired=%d", c.Count.Load(), n, pool.Stat().AcquiredConns())
	}
}

func TestCalculatorConfigurationScalarAndNativeSets(t *testing.T) {
	ctx, pool, c, repo := fixture(t)
	cfg, err := repo.GetByAssetID(ctx, 1)
	if err != nil || cfg == nil || cfg.AssetCode != "asset-1" || cfg.Aggregation != "mean" || len(cfg.Symbols) != 1 || cfg.GroupPriorities[0].Priority != 7 {
		t.Fatalf("scalar projection: %+v, %v", cfg, err)
	}
	assertQueries(t, pool, c, 2)
	symbol := cfg.Symbols[0]
	if symbol.Code != "symbol-1" || symbol.Currency != "usd" || symbol.Conversion.AssetCode != cfg.AssetCode ||
		symbol.Conversion.SymbolCode != symbol.Code || symbol.Conversion.ExchangeRateCode != "dollar" || symbol.Conversion.Multiplier != "0.750" ||
		symbol.Conversion.RoundingIncrement != 100 || len(symbol.Extractors) != 1 || symbol.Extractors[0].ProviderCode != "provider" {
		t.Fatal("conversion or eligible source identity lost")
	}
	for _, size := range []int{1, 10, 100} {
		ids := make([]int64, size)
		for i := range ids {
			ids[i] = int64(i + 1)
		}
		c.Count.Store(0)
		values, err := repo.GetByAssetIDs(ctx, append(ids, 1, -1))
		if err != nil || len(values) != size || !reflect.DeepEqual(values[0], *cfg) {
			t.Fatalf("set size %d: %d, %v", size, len(values), err)
		}
		assertQueries(t, pool, c, 2)
	}
	c.Count.Store(0)
	values, err := repo.GetActive(ctx)
	if err != nil || len(values) != 100 {
		t.Fatalf("active: %d, %v", len(values), err)
	}
	assertQueries(t, pool, c, 2)
	c.Count.Store(0)
	if values, err := repo.GetByAssetIDs(ctx, nil); err != nil || len(values) != 0 {
		t.Fatal(err)
	}
	assertQueries(t, pool, c, 0)
	c.Count.Store(0)
	if value, err := repo.GetByAssetID(ctx, -1); err != nil || value != nil {
		t.Fatal("missing scalar", err)
	}
	assertQueries(t, pool, c, 1)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := repo.GetActive(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
}

func TestCalculatorConfigurationActivityAndRevisions(t *testing.T) {
	ctx, pool, c, repo := fixture(t)
	for _, table := range []string{"source_groups", "providers", "fetchers", "extractors"} {
		if _, err := pool.Exec(ctx, "UPDATE "+table+" SET is_active=false"); err != nil {
			t.Fatal(err)
		}
		c.Count.Store(0)
		cfg, err := repo.GetByAssetID(ctx, 1)
		if err != nil || cfg == nil || len(cfg.Symbols) != 1 || len(cfg.Symbols[0].Extractors) != 0 {
			t.Fatalf("inactive %s: %+v, %v", table, cfg, err)
		}
		assertQueries(t, pool, c, 2)
		if _, err := pool.Exec(ctx, "UPDATE "+table+" SET is_active=true"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, "UPDATE symbols SET is_active=false WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	cfg, err := repo.GetByAssetID(ctx, 1)
	if err != nil || len(cfg.Symbols) != 0 {
		t.Fatal("inactive symbol remained eligible", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE symbols SET is_active=true,currency='rial' WHERE id=1;
 DELETE FROM symbol_conversions WHERE symbol_id=1;
 UPDATE asset_pricing_settings SET is_active=false WHERE asset_id=1;`); err != nil {
		t.Fatal(err)
	}
	cfg, err = repo.GetByAssetID(ctx, 1)
	if err != nil || cfg == nil || cfg.Symbols[0].Currency != "rial" || cfg.Symbols[0].Conversion != nil {
		t.Fatal("manual path retained stale conversion or enforced scheduler flag", err)
	}
	values, err := repo.GetActive(ctx)
	if err != nil || len(values) != 99 {
		t.Fatal("disabled schedule remained active", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE assets SET is_active=false WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	c.Count.Store(0)
	cfg, err = repo.GetByAssetID(ctx, 1)
	if err != nil || cfg != nil {
		t.Fatal("inactive catalog asset remained eligible", err)
	}
	assertQueries(t, pool, c, 1)
	// Repository remains usable inside a caller-owned transaction and does not
	// commit, retain a cursor or cross the Redis/HTTP boundary.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "UPDATE assets SET is_active=true WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	if cfg, err := (postgres.Repository{DB: tx}).GetByAssetID(ctx, 1); err != nil || cfg == nil {
		t.Fatal("caller transaction", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if cfg, err := repo.GetByAssetID(ctx, 1); err != nil || cfg != nil {
		t.Fatal("repository committed caller transaction", err)
	}
}
