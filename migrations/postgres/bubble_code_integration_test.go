//go:build integration

package postgres_test

import (
	"testing"

	"github.com/PapilioVPN/price-api/internal/platform/migrations"
	"github.com/PapilioVPN/price-api/internal/testutil"
	migrationfiles "github.com/PapilioVPN/price-api/migrations/postgres"
)

func TestBubbleCodeMigrationPreservesDataAndRemovesForeignKey(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	provider, err := migrations.Open(pool, migrationfiles.Files)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	if _, err := provider.UpTo(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO assets (title, code) VALUES ($1, $2)", "Gold", "GOLD"); err != nil {
		t.Fatal(err)
	}
	var existingID int64
	if err := pool.QueryRow(ctx, "INSERT INTO bubbles (title, code) VALUES ($1, $2) RETURNING id",
		"Gold bubble", "GOLD").Scan(&existingID); err != nil {
		t.Fatal(err)
	}
	applied, err := provider.UpTo(ctx, 3)
	if err != nil || len(applied) != 1 || applied[0].Source.Version != 3 {
		t.Fatalf("remove bubble foreign key: %+v, %v", applied, err)
	}
	var preservedID int64
	if err := pool.QueryRow(ctx, "SELECT id FROM bubbles WHERE code = $1", "GOLD").Scan(&preservedID); err != nil || preservedID != existingID {
		t.Fatalf("foreign key removal changed existing data: id=%d error=%v", preservedID, err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO bubbles (title, code) VALUES ($1, $2)", "Independent bubble", "gold"); err != nil {
		t.Fatalf("bubble code still requires an asset: %v", err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM assets WHERE code = $1", "GOLD"); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT id FROM bubbles WHERE code = $1", "GOLD").Scan(&preservedID); err != nil || preservedID != existingID {
		t.Fatalf("asset deletion changed the independent bubble: id=%d error=%v", preservedID, err)
	}
	applied, err = provider.UpTo(ctx, 3)
	if err != nil || len(applied) != 0 {
		t.Fatalf("repeat migration: %+v, %v", applied, err)
	}
	// Restore a valid historical relationship before testing the Down migration.
	if _, err := pool.Exec(ctx, "INSERT INTO assets (title, code) VALUES ($1, $2), ($3, $4)",
		"Restored asset", "GOLD", "Independent asset", "gold"); err != nil {
		t.Fatal(err)
	}
	rolledBack, err := provider.Down(ctx)
	if err != nil || rolledBack.Source.Version != 3 {
		t.Fatalf("restore previous schema: %+v, %v", rolledBack, err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM bubbles").Scan(&count); err != nil || count != 2 {
		t.Fatalf("migration rollback changed bubble data: count=%d error=%v", count, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("migration test retained a pooled connection")
	}
}
