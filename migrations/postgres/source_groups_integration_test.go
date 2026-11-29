//go:build integration

package postgres_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/sources/groups/domain"
	"github.com/PapilioVPN/price-api/internal/platform/migrations"
	"github.com/PapilioVPN/price-api/internal/testutil"
	migrationfiles "github.com/PapilioVPN/price-api/migrations/postgres"
)

func TestSourceGroupMigrationRoundTrip(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	provider, err := migrations.Open(pool, migrationfiles.Files)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	if _, err := provider.UpTo(ctx, 4); err != nil {
		t.Fatal(err)
	}
	var assetID int64
	if err := pool.QueryRow(ctx, "INSERT INTO assets (title, code) VALUES ($1, $2) RETURNING id",
		"Gold", "GOLD").Scan(&assetID); err != nil {
		t.Fatal(err)
	}
	applied, err := provider.UpTo(ctx, 5)
	if err != nil || len(applied) != 1 || applied[0].Source.Version != 5 {
		t.Fatalf("upgrade existing catalog: %+v, %v", applied, err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM source_groups").Scan(&count); err != nil || count != 0 {
		t.Fatalf("migration must not seed groups: count=%d error=%v", count, err)
	}
	read := func(row pgx.Row) domain.Group {
		t.Helper()
		var group domain.Group
		if err := row.Scan(&group.ID, &group.Title, &group.Code, &group.IsActive,
			&group.CreatedAt, &group.UpdatedAt); err != nil {
			t.Fatal(err)
		}
		return group
	}
	group := read(pool.QueryRow(ctx, `INSERT INTO source_groups (title, code) VALUES ($1, $2)
		RETURNING id, title, code, is_active, created_at, updated_at`, "تأمین‌کننده", "SUPPLIER"))
	if group.ID <= 0 || group.Title != "تأمین‌کننده" || group.Code != "SUPPLIER" || !group.IsActive ||
		group.CreatedAt.IsZero() || !group.CreatedAt.Equal(group.UpdatedAt) {
		t.Fatalf("stored values or defaults lost: %+v", group)
	}
	other := read(pool.QueryRow(ctx, `INSERT INTO source_groups (title, code, is_active) VALUES ($1, $2, $3)
		RETURNING id, title, code, is_active, created_at, updated_at`, "Another group", "supplier", false))
	if other.ID == group.ID || other.Code != "supplier" || other.IsActive {
		t.Fatalf("case-sensitive code or explicit inactive state lost: %+v", other)
	}
	_, err = pool.Exec(ctx, "INSERT INTO source_groups (title, code) VALUES ($1, $2)", "Duplicate", group.Code)
	var conflict *pgconn.PgError
	if !errors.As(err, &conflict) || conflict.Code != "23505" || conflict.ConstraintName != "source_groups_code_key" {
		t.Fatalf("duplicate code must conflict: %v", err)
	}
	if applied, err := provider.UpTo(ctx, 5); err != nil || len(applied) != 0 {
		t.Fatalf("repeat migration: %+v, %v", applied, err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM source_groups").Scan(&count); err != nil || count != 2 {
		t.Fatalf("repeat migration changed groups: count=%d error=%v", count, err)
	}
	rolledBack, err := provider.Down(ctx)
	if err != nil || rolledBack.Source.Version != 5 {
		t.Fatalf("down group migration: %+v, %v", rolledBack, err)
	}
	var table *string
	if err := pool.QueryRow(ctx, "SELECT to_regclass('source_groups')::text").Scan(&table); err != nil || table != nil {
		t.Fatalf("down migration left groups: table=%v error=%v", table, err)
	}
	var preservedID int64
	if err := pool.QueryRow(ctx, "SELECT id FROM assets WHERE code = $1", "GOLD").Scan(&preservedID); err != nil || preservedID != assetID {
		t.Fatalf("migration changed existing catalog data: id=%d error=%v", preservedID, err)
	}
	if applied, err := provider.UpTo(ctx, 5); err != nil || len(applied) != 1 {
		t.Fatalf("reapply group migration: %+v, %v", applied, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("migration retained a pooled connection")
	}
}
