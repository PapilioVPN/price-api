//go:build integration

package postgres_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/domain"
	"github.com/PapilioVPN/price-api/internal/platform/migrations"
	"github.com/PapilioVPN/price-api/internal/testutil"
	migrationfiles "github.com/PapilioVPN/price-api/migrations/postgres"
)

func TestAssetMigrationRoundTrip(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	provider, err := migrations.Open(pool, migrationfiles.Files)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	applied, err := provider.UpTo(ctx, 1)
	if err != nil || len(applied) != 1 || applied[0].Source.Version != 1 {
		t.Fatalf("apply embedded migration: %+v, %v", applied, err)
	}
	read := func(row pgx.Row) domain.Asset {
		t.Helper()
		var asset domain.Asset
		err := row.Scan(&asset.ID, &asset.Title, &asset.Code, &asset.IsActive,
			&asset.Color, &asset.IconURL, &asset.Priority, &asset.CreatedAt, &asset.UpdatedAt)
		if err != nil {
			t.Fatal(err)
		}
		return asset
	}
	asset := read(pool.QueryRow(ctx, `INSERT INTO assets (title, code) VALUES ($1, $2)
		RETURNING id, title, code, is_active, color, icon_url, priority, created_at, updated_at`, "طلای ۱۸ عیار", "GOLD_18"))
	if asset.ID <= 0 || asset.Title != "طلای ۱۸ عیار" || asset.Code != "GOLD_18" || !asset.IsActive ||
		asset.Color != nil || asset.IconURL != nil || asset.Priority != 0 ||
		asset.CreatedAt.IsZero() || !asset.UpdatedAt.Equal(asset.CreatedAt) {
		t.Fatalf("incorrect stored asset defaults: %+v", asset)
	}
	profile := read(pool.QueryRow(ctx, `INSERT INTO assets (title, code, is_active, color, icon_url, priority)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, title, code, is_active, color, icon_url, priority, created_at, updated_at`,
		"Gold", "gold_18", false, "#FFD700", "https://example.test/gold.svg", 7))
	if profile.ID == asset.ID || profile.Code != "gold_18" || profile.IsActive || profile.Priority != 7 ||
		profile.Color == nil || *profile.Color != "#FFD700" ||
		profile.IconURL == nil || *profile.IconURL != "https://example.test/gold.svg" {
		t.Fatalf("profile fields or case-sensitive codes were lost: %+v", profile)
	}
	_, err = pool.Exec(ctx, "INSERT INTO assets (title, code) VALUES ($1, $2)", "Duplicate", asset.Code)
	var conflict *pgconn.PgError
	if !errors.As(err, &conflict) || conflict.Code != "23505" || conflict.ConstraintName != "assets_code_key" {
		t.Fatalf("duplicate code must conflict: %v", err)
	}
	applied, err = provider.UpTo(ctx, 1)
	if err != nil || len(applied) != 0 {
		t.Fatalf("repeat migration must skip applied SQL: %+v, %v", applied, err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM assets").Scan(&count); err != nil || count != 2 {
		t.Fatalf("repeat migration changed asset data: %d, %v", count, err)
	}
	rolledBack, err := provider.Down(ctx)
	if err != nil || rolledBack.Source.Version != 1 {
		t.Fatalf("down migration: %+v, %v", rolledBack, err)
	}
	var table *string
	if err := pool.QueryRow(ctx, "SELECT to_regclass('assets')::text").Scan(&table); err != nil || table != nil {
		t.Fatalf("down migration did not remove assets: table=%v error=%v", table, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("migration test retained a pooled connection")
	}
}
