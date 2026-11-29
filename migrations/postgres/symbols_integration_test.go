//go:build integration

package postgres_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/platform/migrations"
	"github.com/PapilioVPN/price-api/internal/testutil"
	migrationfiles "github.com/PapilioVPN/price-api/migrations/postgres"
)

func TestSymbolMigrationRoundTrip(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	provider, err := migrations.Open(pool, migrationfiles.Files)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	if _, err := provider.UpTo(ctx, 3); err != nil {
		t.Fatal(err)
	}
	var assetID, otherAssetID, bubbleID int64
	if err := pool.QueryRow(ctx, "INSERT INTO assets (title, code) VALUES ($1, $2) RETURNING id",
		"Gold", "GOLD").Scan(&assetID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO assets (title, code) VALUES ($1, $2) RETURNING id",
		"Silver", "SILVER").Scan(&otherAssetID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO bubbles (title, code) VALUES ($1, $2) RETURNING id",
		"Gold bubble", "GOLD").Scan(&bubbleID); err != nil {
		t.Fatal(err)
	}
	applied, err := provider.UpTo(ctx, 4)
	if err != nil || len(applied) != 1 || applied[0].Source.Version != 4 {
		t.Fatalf("upgrade existing catalog: %+v, %v", applied, err)
	}
	read := func(row pgx.Row) domain.Symbol {
		t.Helper()
		var symbol domain.Symbol
		if err := row.Scan(&symbol.ID, &symbol.AssetID, &symbol.Title, &symbol.Code, &symbol.Currency,
			&symbol.IsActive, &symbol.Description, &symbol.Color, &symbol.IconURL, &symbol.Priority,
			&symbol.CreatedAt, &symbol.UpdatedAt); err != nil {
			t.Fatal(err)
		}
		return symbol
	}
	symbol := read(pool.QueryRow(ctx, `INSERT INTO symbols (asset_id, title, code, currency)
		VALUES ($1, $2, $3, $4) RETURNING id, asset_id, title, code, currency, is_active,
		description, color, icon_url, priority, created_at, updated_at`,
		assetID, "گرم طلا", "GOLD_GRAM", domain.CurrencyRial))
	if symbol.ID <= 0 || symbol.AssetID != assetID || symbol.Title != "گرم طلا" ||
		symbol.Code != "GOLD_GRAM" || symbol.Currency != domain.CurrencyRial || !symbol.IsActive ||
		symbol.Description != nil || symbol.Color != nil || symbol.IconURL != nil || symbol.Priority != 0 ||
		symbol.CreatedAt.IsZero() || !symbol.CreatedAt.Equal(symbol.UpdatedAt) {
		t.Fatalf("symbol values or defaults lost: %+v", symbol)
	}
	// The same asset accepts multiple symbols, with distinct case-sensitive codes.
	other := read(pool.QueryRow(ctx, `INSERT INTO symbols
		(asset_id, title, code, currency, is_active, description, color, icon_url, priority)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, asset_id, title, code, currency, is_active,
		description, color, icon_url, priority, created_at, updated_at`,
		assetID, "Gold ounce", "gold_gram", domain.CurrencyUSD, false,
		"Quoted in cents", "#FFD700", "https://example.test/gold.svg", 7))
	if other.ID == symbol.ID || other.AssetID != assetID || other.Code != "gold_gram" ||
		other.Currency != domain.CurrencyUSD || other.IsActive || other.Priority != 7 ||
		other.Description == nil || *other.Description != "Quoted in cents" ||
		other.Color == nil || *other.Color != "#FFD700" ||
		other.IconURL == nil || *other.IconURL != "https://example.test/gold.svg" {
		t.Fatalf("symbol profile or case-sensitive code lost: %+v", other)
	}
	_, err = pool.Exec(ctx, "INSERT INTO symbols (asset_id, title, code, currency) VALUES ($1, $2, $3, $4)",
		otherAssetID, "Duplicate", symbol.Code, domain.CurrencyRial)
	var conflict *pgconn.PgError
	if !errors.As(err, &conflict) || conflict.Code != "23505" || conflict.ConstraintName != "symbols_code_key" {
		t.Fatalf("code must be unique across assets: %v", err)
	}
	_, err = pool.Exec(ctx, "INSERT INTO symbols (asset_id, title, code, currency) VALUES ($1, $2, $3, $4)",
		int64(-1), "Missing asset", "ORPHAN", domain.CurrencyRial)
	var missingAsset *pgconn.PgError
	if !errors.As(err, &missingAsset) || missingAsset.Code != "23503" || missingAsset.ConstraintName != "symbols_asset_id_fkey" {
		t.Fatalf("symbol must belong to an existing asset: %v", err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO symbols (asset_id, title, code, currency) VALUES ($1, $2, $3, $4)",
		otherAssetID, "Silver gram", "SILVER_GRAM", domain.CurrencyRial); err != nil {
		t.Fatal(err)
	}
	applied, err = provider.UpTo(ctx, 4)
	if err != nil || len(applied) != 0 {
		t.Fatalf("repeat migration: %+v, %v", applied, err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM symbols").Scan(&count); err != nil || count != 3 {
		t.Fatalf("repeat migration changed symbols: count=%d error=%v", count, err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM assets WHERE id = $1", assetID); err != nil {
		t.Fatal(err)
	}
	var remainingAssetID int64
	if err := pool.QueryRow(ctx, "SELECT count(*), min(asset_id) FROM symbols").Scan(&count, &remainingAssetID); err != nil ||
		count != 1 || remainingAssetID != otherAssetID {
		t.Fatalf("asset deletion must remove only its symbols: count=%d asset=%d error=%v", count, remainingAssetID, err)
	}
	rolledBack, err := provider.Down(ctx)
	if err != nil || rolledBack.Source.Version != 4 {
		t.Fatalf("down symbol migration: %+v, %v", rolledBack, err)
	}
	var table *string
	if err := pool.QueryRow(ctx, "SELECT to_regclass('symbols')::text").Scan(&table); err != nil || table != nil {
		t.Fatalf("down migration left symbols: table=%v error=%v", table, err)
	}
	var preservedAssetID, preservedBubbleID int64
	if err := pool.QueryRow(ctx, "SELECT id FROM assets WHERE code = $1", "SILVER").Scan(&preservedAssetID); err != nil || preservedAssetID != otherAssetID {
		t.Fatalf("migration changed an unrelated asset: id=%d error=%v", preservedAssetID, err)
	}
	if err := pool.QueryRow(ctx, "SELECT id FROM bubbles WHERE code = $1", "GOLD").Scan(&preservedBubbleID); err != nil || preservedBubbleID != bubbleID {
		t.Fatalf("asset deletion or migration changed an independent bubble: id=%d error=%v", preservedBubbleID, err)
	}
	if applied, err := provider.UpTo(ctx, 4); err != nil || len(applied) != 1 {
		t.Fatalf("reapply symbol migration: %+v, %v", applied, err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM symbols").Scan(&count); err != nil || count != 0 {
		t.Fatalf("migration must not seed symbols: count=%d error=%v", count, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("migration retained a pooled connection")
	}
}
