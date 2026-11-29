//go:build integration

package postgres_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/domain"
	"github.com/PapilioVPN/price-api/internal/platform/migrations"
	"github.com/PapilioVPN/price-api/internal/testutil"
	migrationfiles "github.com/PapilioVPN/price-api/migrations/postgres"
)

func TestBubbleMigrationRoundTrip(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	provider, err := migrations.Open(pool, migrationfiles.Files)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	if _, err := provider.UpTo(ctx, 1); err != nil {
		t.Fatal(err)
	}
	// Upgrade an existing asset catalog, rather than testing only an empty install.
	var assetID int64
	if err := pool.QueryRow(ctx, "INSERT INTO assets (title, code) VALUES ($1, $2) RETURNING id",
		"Gold", "GOLD_18").Scan(&assetID); err != nil {
		t.Fatal(err)
	}
	applied, err := provider.UpTo(ctx, 2)
	if err != nil || len(applied) != 1 || applied[0].Source.Version != 2 {
		t.Fatalf("upgrade asset catalog: %+v, %v", applied, err)
	}
	read := func(row pgx.Row) domain.Bubble {
		t.Helper()
		var bubble domain.Bubble
		if err := row.Scan(&bubble.ID, &bubble.Title, &bubble.Code, &bubble.IsActive,
			&bubble.Color, &bubble.IconURL, &bubble.Priority, &bubble.CreatedAt, &bubble.UpdatedAt); err != nil {
			t.Fatal(err)
		}
		return bubble
	}
	bubble := read(pool.QueryRow(ctx, `INSERT INTO bubbles (title, code) VALUES ($1, $2)
		RETURNING id, title, code, is_active, color, icon_url, priority, created_at, updated_at`,
		"حباب طلای ۱۸ عیار", "GOLD_18"))
	if bubble.ID <= 0 || bubble.Title != "حباب طلای ۱۸ عیار" || bubble.Code != "GOLD_18" || !bubble.IsActive ||
		bubble.Color != nil || bubble.IconURL != nil || bubble.Priority != 0 ||
		bubble.CreatedAt.IsZero() || !bubble.UpdatedAt.Equal(bubble.CreatedAt) {
		t.Fatalf("incorrect stored bubble defaults: %+v", bubble)
	}
	_, err = pool.Exec(ctx, "INSERT INTO bubbles (title, code) VALUES ($1, $2)", "Wrong case", "gold_18")
	var missingAsset *pgconn.PgError
	if !errors.As(err, &missingAsset) || missingAsset.Code != "23503" || missingAsset.ConstraintName != "bubbles_asset_code_fkey" {
		t.Fatalf("bubble must reference an exact existing asset code: %v", err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO assets (title, code) VALUES ($1, $2)", "Gold", "gold_18"); err != nil {
		t.Fatal(err)
	}
	profile := read(pool.QueryRow(ctx, `INSERT INTO bubbles (title, code, is_active, color, icon_url, priority)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, title, code, is_active, color, icon_url, priority, created_at, updated_at`,
		"Gold bubble", "gold_18", false, "#FFD700", "https://example.test/bubble.svg", 7))
	if profile.ID == bubble.ID || profile.Code != "gold_18" || profile.IsActive || profile.Priority != 7 ||
		profile.Color == nil || *profile.Color != "#FFD700" ||
		profile.IconURL == nil || *profile.IconURL != "https://example.test/bubble.svg" {
		t.Fatalf("profile fields or case-sensitive codes were lost: %+v", profile)
	}
	_, err = pool.Exec(ctx, "INSERT INTO bubbles (title, code) VALUES ($1, $2)", "Duplicate", bubble.Code)
	var conflict *pgconn.PgError
	if !errors.As(err, &conflict) || conflict.Code != "23505" || conflict.ConstraintName != "bubbles_code_key" {
		t.Fatalf("duplicate bubble code must conflict: %v", err)
	}
	applied, err = provider.UpTo(ctx, 2)
	if err != nil || len(applied) != 0 {
		t.Fatalf("repeat migration must skip applied SQL: %+v, %v", applied, err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM bubbles").Scan(&count); err != nil || count != 2 {
		t.Fatalf("repeat migration changed bubble data: %d, %v", count, err)
	}
	rolledBack, err := provider.Down(ctx)
	if err != nil || rolledBack.Source.Version != 2 {
		t.Fatalf("down bubble migration: %+v, %v", rolledBack, err)
	}
	var table *string
	if err := pool.QueryRow(ctx, "SELECT to_regclass('bubbles')::text").Scan(&table); err != nil || table != nil {
		t.Fatalf("down migration did not remove bubbles: table=%v error=%v", table, err)
	}
	var preservedID int64
	if err := pool.QueryRow(ctx, "SELECT id FROM assets WHERE code = $1", "GOLD_18").Scan(&preservedID); err != nil || preservedID != assetID {
		t.Fatalf("bubble migration changed an existing asset: id=%d error=%v", preservedID, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("migration test retained a pooled connection")
	}
}
