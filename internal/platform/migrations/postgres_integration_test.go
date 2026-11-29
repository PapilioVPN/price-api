//go:build integration

package migrations_test

import (
	"context"
	"errors"
	"testing"
	"testing/fstest"
	"time"

	"github.com/pressly/goose/v3"

	"github.com/PapilioVPN/price-api/internal/platform/migrations"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestFailedMigrationRollsBackSchemaAndVersion(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	files := fstest.MapFS{"000001_probe.sql": {Data: []byte(`-- +goose Up
CREATE TABLE migration_probe (id bigint PRIMARY KEY);
INSERT INTO migration_probe VALUES (1);
SELECT 1 / 0;
-- +goose Down
DROP TABLE migration_probe;
`)}}
	provider, err := migrations.Open(pool, files)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Up(ctx); err == nil {
		t.Fatal("invalid SQL migration succeeded")
	}
	status, err := provider.Status(ctx)
	if err != nil || len(status) != 1 || status[0].State != goose.StatePending {
		t.Fatalf("failed migration was recorded as applied: %+v, %v", status, err)
	}
	var table *string
	if err := pool.QueryRow(ctx, "SELECT to_regclass('migration_probe')::text").Scan(&table); err != nil || table != nil {
		t.Fatalf("failed migration left partial schema: %v, %v", table, err)
	}
	if err := provider.Close(); err != nil {
		t.Fatal(err)
	}
	if err := pool.Ping(ctx); err != nil || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("closing Goose closed or retained the caller's pool: %v", err)
	}
	// A new provider can apply a corrected, previously uncommitted migration.
	files["000001_probe.sql"].Data = []byte(`-- +goose Up
CREATE TABLE migration_probe (id bigint PRIMARY KEY);
INSERT INTO migration_probe VALUES (1);
-- +goose Down
DROP TABLE migration_probe;
`)
	provider, err = migrations.Open(pool, files)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	if applied, err := provider.Up(ctx); err != nil || len(applied) != 1 {
		t.Fatalf("corrected migration could not recover: %+v, %v", applied, err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM migration_probe").Scan(&count); err != nil || count != 1 {
		t.Fatalf("corrected migration data: %d, %v", count, err)
	}
}

func TestMigrationCancellationRollsBackAndReleasesConnection(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	files := fstest.MapFS{"000001_cancel.sql": {Data: []byte(`-- +goose Up
CREATE TABLE cancellation_probe (id bigint);
SELECT pg_sleep(5);
-- +goose Down
DROP TABLE cancellation_probe;
`)}}
	provider, err := migrations.Open(pool, files)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	// Initialize Goose's version table outside the cancellation deadline so the
	// test interrupts migration SQL rather than racing first-use setup under load.
	initial, err := provider.Status(ctx)
	if err != nil || len(initial) != 1 || initial[0].State != goose.StatePending {
		t.Fatalf("prepare pending migration: %+v, %v", initial, err)
	}
	deadline, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, err := provider.Up(deadline); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("migration lost cancellation: %v", err)
	}
	var table *string
	if err := pool.QueryRow(ctx, "SELECT to_regclass('cancellation_probe')::text").Scan(&table); err != nil || table != nil {
		t.Fatalf("interrupted migration committed partial schema: %v, %v", table, err)
	}
	status, err := provider.Status(ctx)
	if err != nil || len(status) != 1 || status[0].State != goose.StatePending || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("interrupted migration changed its version or retained a connection: %+v, %v", status, err)
	}
}
