//go:build integration

package seed_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PapilioVPN/price-api/internal/seed"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func snapshot(t *testing.T, ctx context.Context, pool *pgxpool.Pool) string {
	t.Helper()
	var result string
	err := pool.QueryRow(ctx, `SELECT jsonb_build_object(
 'assets',(SELECT jsonb_agg(t ORDER BY id) FROM assets t),
 'bubbles',(SELECT jsonb_agg(t ORDER BY id) FROM bubbles t),
 'symbols',(SELECT jsonb_agg(t ORDER BY id) FROM symbols t),
 'groups',(SELECT jsonb_agg(t ORDER BY id) FROM source_groups t),
 'providers',(SELECT jsonb_agg(t ORDER BY id) FROM providers t),
 'fetchers',(SELECT jsonb_agg(t ORDER BY id) FROM fetchers t),
 'extractors',(SELECT jsonb_agg(t ORDER BY id) FROM extractors t),
 'settings',(SELECT jsonb_agg(t) FROM pricing_settings t),
 'asset_settings',(SELECT jsonb_agg(t ORDER BY asset_id) FROM asset_pricing_settings t),
 'conversions',(SELECT jsonb_agg(t ORDER BY symbol_id) FROM symbol_conversions t),
 'derivations',(SELECT jsonb_agg(t ORDER BY asset_code) FROM asset_derivations t),
 'bubble_settings',(SELECT jsonb_agg(t ORDER BY bubble_code) FROM bubble_pricing_settings t),
 'logins',(SELECT jsonb_agg(t ORDER BY provider_id) FROM logins t))::text`).Scan(&result)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestSeedIsAdditiveAndDoesNotOverwriteOperatorConfiguration(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	changes, err := seed.Run(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if counter.Count.Load() != 15 {
		t.Fatalf("seed must use 13 set writes plus BEGIN/COMMIT, got %d", counter.Count.Load())
	}
	var inserted int64
	for _, change := range changes {
		inserted += change.Inserted
	}
	if inserted == 0 {
		t.Fatal("initial dataset was not installed")
	}
	// These edits intentionally differ from every default and must survive reruns.
	_, err = pool.Exec(ctx, `UPDATE assets SET title='Operator title',color='#123456',is_hidden=TRUE,is_active=FALSE WHERE code='gold18';
 UPDATE providers SET credentials='{"Authorization":"operator-owned-value"}',is_active=TRUE WHERE code='mirrokni';
 UPDATE logins SET inputs='{"username":"operator-owned-user"}',is_active=TRUE;
 UPDATE pricing_settings SET engine_enabled=FALSE,engine_interval_ns=17000000000;
 UPDATE asset_pricing_settings SET aggregation='max',group_priorities='[]';
 UPDATE symbol_conversions SET multiplier='17' WHERE symbol_id=(SELECT id FROM symbols WHERE code='gold18_gram');
 UPDATE asset_derivations SET multiplier='2' WHERE asset_code='mazane18';`)
	if err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, ctx, pool)
	counter.Count.Store(0)
	changes, err = seed.Run(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if counter.Count.Load() != 15 {
		t.Fatal("repeat seed added per-record reads or writes")
	}
	for _, change := range changes {
		if change.Inserted != 0 {
			t.Fatalf("duplicate insert into %s", change.Table)
		}
	}
	if after := snapshot(t, ctx, pool); after != before {
		t.Fatal("seed changed existing records, timestamps or credentials")
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("seed retained a PostgreSQL connection")
	}
}

func TestSeedRollsBackTheWholeDatasetOnLateFailure(t *testing.T) {
	ctx, pool, _ := testutil.Postgres(t)
	if _, err := pool.Exec(ctx, "ALTER TABLE logins RENAME TO unavailable_logins"); err != nil {
		t.Fatal(err)
	}
	_, err := seed.Run(ctx, pool)
	var native *pgconn.PgError
	if !errors.As(err, &native) || native.Code != "42P01" {
		t.Fatalf("expected inspectable final-stage failure: %v", err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM assets").Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial seed survived rollback: %d, %v", count, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := seed.Run(cancelled, pool); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
}

// Recorded public responses are controlled fixtures, not evidence of live
// availability from CI. Live endpoints were separately read on 2026-11-18.
func responses(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	data, err := os.ReadFile("testdata/quotes.json")
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]json.RawMessage
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

var observationTime = time.Date(2026, 11, 18, 6, 4, 30, 0, time.UTC)
