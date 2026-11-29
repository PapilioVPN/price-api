//go:build integration

package postgres_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
	"github.com/PapilioVPN/price-api/internal/platform/migrations"
	"github.com/PapilioVPN/price-api/internal/testutil"
	migrationfiles "github.com/PapilioVPN/price-api/migrations/postgres"
)

func TestProviderMigrationRoundTrip(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	migrator, err := migrations.Open(pool, migrationfiles.Files)
	if err != nil {
		t.Fatal(err)
	}
	defer migrator.Close()
	if _, err := migrator.UpTo(ctx, 5); err != nil {
		t.Fatal(err)
	}
	var groupID int64
	if err := pool.QueryRow(ctx, "INSERT INTO source_groups (title, code) VALUES ($1, $2) RETURNING id",
		"Suppliers", "SUPPLIER").Scan(&groupID); err != nil {
		t.Fatal(err)
	}
	if applied, err := migrator.UpTo(ctx, 6); err != nil || len(applied) != 1 || applied[0].Source.Version != 6 {
		t.Fatalf("upgrade existing sources: %+v, %v", applied, err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM providers").Scan(&count); err != nil || count != 0 {
		t.Fatalf("migration must not seed providers: count=%d error=%v", count, err)
	}
	read := func(row pgx.Row) domain.Provider {
		t.Helper()
		var provider domain.Provider
		if err := row.Scan(&provider.ID, &provider.GroupID, &provider.Title, &provider.Code, &provider.IsActive,
			&provider.WebsiteURL, &provider.IconURL, &provider.Color, &provider.CreatedAt, &provider.UpdatedAt); err != nil {
			t.Fatal(err)
		}
		return provider
	}
	provider := read(pool.QueryRow(ctx, `INSERT INTO providers (group_id, title, code) VALUES ($1, $2, $3)
		RETURNING id, group_id, title, code, is_active, website_url, icon_url, color, created_at, updated_at`,
		groupID, "منبع طلا", "GOLD"))
	if provider.ID <= 0 || provider.GroupID != groupID || provider.Title != "منبع طلا" || provider.Code != "GOLD" || !provider.IsActive ||
		provider.WebsiteURL != nil || provider.IconURL != nil || provider.Color != nil ||
		provider.CreatedAt.IsZero() || !provider.CreatedAt.Equal(provider.UpdatedAt) {
		t.Fatalf("provider values or defaults lost: %+v", provider)
	}
	other := read(pool.QueryRow(ctx, `INSERT INTO providers (group_id, title, code, is_active, website_url, icon_url, color)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, group_id, title, code, is_active, website_url, icon_url, color, created_at, updated_at`,
		groupID, "Another source", "gold", false, "https://example.test", "/icons/gold.svg", "#FFD700"))
	if other.ID == provider.ID || other.GroupID != groupID || other.Code != "gold" || other.IsActive ||
		other.WebsiteURL == nil || *other.WebsiteURL != "https://example.test" ||
		other.IconURL == nil || *other.IconURL != "/icons/gold.svg" || other.Color == nil || *other.Color != "#FFD700" {
		t.Fatalf("metadata, inactive state or exact code lost: %+v", other)
	}
	_, err = pool.Exec(ctx, "INSERT INTO providers (group_id, title, code) VALUES ($1, $2, $3)", groupID, "Duplicate", provider.Code)
	var conflict *pgconn.PgError
	if !errors.As(err, &conflict) || conflict.Code != "23505" || conflict.ConstraintName != "providers_code_key" {
		t.Fatalf("duplicate provider code must conflict: %v", err)
	}
	_, err = pool.Exec(ctx, "INSERT INTO providers (group_id, title, code) VALUES ($1, $2, $3)", int64(-1), "Orphan", "ORPHAN")
	var missingGroup *pgconn.PgError
	if !errors.As(err, &missingGroup) || missingGroup.Code != "23503" || missingGroup.ConstraintName != "providers_group_id_fkey" {
		t.Fatalf("provider must reference an existing group: %v", err)
	}
	_, err = pool.Exec(ctx, "DELETE FROM source_groups WHERE id = $1", groupID)
	var referenced *pgconn.PgError
	if !errors.As(err, &referenced) || referenced.Code != "23001" || referenced.ConstraintName != "providers_group_id_fkey" {
		t.Fatalf("referenced group deletion must be restricted: %v", err)
	}
	if applied, err := migrator.UpTo(ctx, 6); err != nil || len(applied) != 0 {
		t.Fatalf("repeat migration: %+v, %v", applied, err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM providers").Scan(&count); err != nil || count != 2 {
		t.Fatalf("repeat migration changed providers: count=%d error=%v", count, err)
	}
	rolledBack, err := migrator.Down(ctx)
	if err != nil || rolledBack.Source.Version != 6 {
		t.Fatalf("down provider migration: %+v, %v", rolledBack, err)
	}
	var table *string
	if err := pool.QueryRow(ctx, "SELECT to_regclass('providers')::text").Scan(&table); err != nil || table != nil {
		t.Fatalf("down migration left providers: table=%v error=%v", table, err)
	}
	var preservedID int64
	if err := pool.QueryRow(ctx, "SELECT id FROM source_groups WHERE code = $1", "SUPPLIER").Scan(&preservedID); err != nil || preservedID != groupID {
		t.Fatalf("provider migration changed the existing group: id=%d error=%v", preservedID, err)
	}
	if applied, err := migrator.UpTo(ctx, 6); err != nil || len(applied) != 1 {
		t.Fatalf("reapply provider migration: %+v, %v", applied, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("migration retained a pooled connection")
	}
}
