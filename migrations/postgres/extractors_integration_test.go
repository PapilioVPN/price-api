//go:build integration

package postgres_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
	"github.com/PapilioVPN/price-api/internal/platform/migrations"
	"github.com/PapilioVPN/price-api/internal/testutil"
	migrationfiles "github.com/PapilioVPN/price-api/migrations/postgres"
)

func TestExtractorMigrationRoundTrip(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	migrator, err := migrations.Open(pool, migrationfiles.Files)
	if err != nil {
		t.Fatal(err)
	}
	defer migrator.Close()
	if _, err := migrator.UpTo(ctx, 8); err != nil {
		t.Fatal(err)
	}
	var providerID, fetcherID, otherFetcherID, assetID, symbolID, otherSymbolID int64
	if err := pool.QueryRow(ctx, `WITH g AS (
		INSERT INTO source_groups (title, code) VALUES ('Suppliers', 'SUPPLIER') RETURNING id
	) INSERT INTO providers (group_id, title, code, credentials)
		SELECT id, 'Existing provider', 'PROVIDER', '{"token":"retained"}'::jsonb FROM g RETURNING id`).Scan(&providerID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO logins (provider_id, is_active) VALUES ($1, false)", providerID); err != nil {
		t.Fatal(err)
	}
	for i, target := range []*int64{&fetcherID, &otherFetcherID} {
		if err := pool.QueryRow(ctx, `INSERT INTO fetchers (provider_id, title, code, request, poll_interval_ns)
			VALUES ($1, 'Existing request', $2, '{"Method":"GET","URL":"https://example.invalid/quotes","Timeout":1000000000}', 5000000000)
			RETURNING id`, providerID, []string{"FIRST", "SECOND"}[i]).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	if err := pool.QueryRow(ctx, "INSERT INTO assets (title, code) VALUES ('Gold', 'GOLD') RETURNING id").Scan(&assetID); err != nil {
		t.Fatal(err)
	}
	for i, target := range []*int64{&symbolID, &otherSymbolID} {
		if err := pool.QueryRow(ctx, `INSERT INTO symbols (asset_id, title, code, currency)
			VALUES ($1, 'Existing symbol', $2, 'rial') RETURNING id`, assetID, []string{"GOLD_GRAM", "GOLD_CASH"}[i]).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	if applied, err := migrator.UpTo(ctx, 9); err != nil || len(applied) != 1 || applied[0].Source.Version != 9 {
		t.Fatalf("upgrade existing sources: %+v, %v", applied, err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM extractors").Scan(&count); err != nil || count != 0 {
		t.Fatalf("migration must not seed extractors: count=%d error=%v", count, err)
	}
	read := func(row pgx.Row) domain.Extractor {
		t.Helper()
		var value domain.Extractor
		if err := row.Scan(&value.ID, &value.FetcherID, &value.SymbolID, &value.Title, &value.Code,
			&value.IsActive, &value.Format, &value.Fields, &value.CreatedAt, &value.UpdatedAt); err != nil {
			t.Fatal(err)
		}
		return value
	}
	want := domain.Extractor{FetcherID: fetcherID, SymbolID: symbolID, Title: "قیمت طلا", Code: "GOLD_QUOTE",
		IsActive: true, Format: domain.FormatJSON, Fields: domain.Fields{
			Price:     &domain.Field{Path: "$.quotes['gold/18'].price", OnMissing: domain.MissingError},
			BuyPrice:  &domain.Field{Path: "$.quotes['gold/18'].buy", OnMissing: domain.MissingMarketClosed},
			SellPrice: &domain.Field{Path: "$.quotes['gold/18'].sell", OnMissing: domain.MissingError},
			Fee:       &domain.Field{Path: "$.quotes['gold/18'].fee", OnMissing: domain.MissingOmit},
		}}
	got := read(pool.QueryRow(ctx, `INSERT INTO extractors (fetcher_id, symbol_id, title, code, format, fields)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, fetcher_id, symbol_id, title, code, is_active, format, fields, created_at, updated_at`,
		want.FetcherID, want.SymbolID, want.Title, want.Code, want.Format, want.Fields))
	want.ID, want.CreatedAt, want.UpdatedAt = got.ID, got.CreatedAt, got.UpdatedAt
	if got.ID <= 0 || got.CreatedAt.IsZero() || !got.CreatedAt.Equal(got.UpdatedAt) || !reflect.DeepEqual(got, want) {
		t.Fatalf("JSONB round trip lost field paths, policies or defaults: %+v", got)
	}
	// Several mappings may share a fetcher and symbol; codes remain case-sensitive.
	xmlFields := domain.Fields{Price: &domain.Field{Path: "/quotes/gold/@price", OnMissing: domain.MissingError}}
	second := read(pool.QueryRow(ctx, `INSERT INTO extractors (fetcher_id, symbol_id, title, code, is_active, format, fields)
		VALUES ($1, $2, 'XML mapping', 'gold_quote', false, $3, $4)
		RETURNING id, fetcher_id, symbol_id, title, code, is_active, format, fields, created_at, updated_at`,
		fetcherID, symbolID, domain.FormatXML, xmlFields))
	if second.ID == got.ID || second.IsActive || second.Format != domain.FormatXML || !reflect.DeepEqual(second.Fields, xmlFields) {
		t.Fatalf("XML mapping lost exact code, activity or absent fields: %+v", second)
	}
	for _, test := range []struct {
		fetcherID, symbolID     int64
		code, state, constraint string
	}{
		{otherFetcherID, otherSymbolID, want.Code, "23505", "extractors_code_key"},
		{-1, symbolID, "MISSING_FETCHER", "23503", "extractors_fetcher_id_fkey"},
		{fetcherID, -1, "MISSING_SYMBOL", "23503", "extractors_symbol_id_fkey"},
	} {
		_, err := pool.Exec(ctx, `INSERT INTO extractors (fetcher_id, symbol_id, title, code, format, fields)
			VALUES ($1, $2, 'Invalid identity', $3, $4, $5)`, test.fetcherID, test.symbolID, test.code, want.Format, want.Fields)
		var native *pgconn.PgError
		if !errors.As(err, &native) || native.Code != test.state || native.ConstraintName != test.constraint {
			t.Fatalf("identity constraint %s: %v", test.constraint, err)
		}
	}
	if applied, err := migrator.UpTo(ctx, 9); err != nil || len(applied) != 0 {
		t.Fatalf("repeat migration: %+v, %v", applied, err)
	}
	preserved := read(pool.QueryRow(ctx, `SELECT id, fetcher_id, symbol_id, title, code, is_active,
		format, fields, created_at, updated_at FROM extractors WHERE id=$1`, got.ID))
	if !reflect.DeepEqual(preserved, got) {
		t.Fatal("repeat migration changed an existing mapping")
	}
	// Removing one parent removes only its dependent mappings, leaving the other parent intact.
	if _, err := pool.Exec(ctx, `INSERT INTO extractors (fetcher_id, symbol_id, title, code, format, fields)
		VALUES ($1, $2, 'Other mapping', 'OTHER', $3, $4)`, otherFetcherID, otherSymbolID, domain.FormatXML, xmlFields); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM fetchers WHERE id=$1", fetcherID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM extractors").Scan(&count); err != nil || count != 1 {
		t.Fatalf("fetcher deletion removed unrelated mappings: count=%d error=%v", count, err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM symbols WHERE id=$1", symbolID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("fetcher deletion changed target symbol: count=%d error=%v", count, err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM symbols WHERE id=$1", otherSymbolID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM extractors").Scan(&count); err != nil || count != 0 {
		t.Fatalf("symbol deletion left a mapping: count=%d error=%v", count, err)
	}
	// Keep a live mapping for Down to prove only the new table is removed.
	if _, err := pool.Exec(ctx, `INSERT INTO extractors (fetcher_id, symbol_id, title, code, format, fields)
		VALUES ($1, $2, 'Retained until down', 'RETAINED', $3, $4)`, otherFetcherID, symbolID, want.Format, want.Fields); err != nil {
		t.Fatal(err)
	}
	if down, err := migrator.Down(ctx); err != nil || down.Source.Version != 9 {
		t.Fatalf("down extractor migration: %+v, %v", down, err)
	}
	var table *string
	if err := pool.QueryRow(ctx, "SELECT to_regclass('extractors')::text").Scan(&table); err != nil || table != nil {
		t.Fatalf("down left extractors: %v", err)
	}
	var token, requestURL, symbolCode string
	var loginActive bool
	var interval int64
	if err := pool.QueryRow(ctx, `SELECT p.credentials->>'token', l.is_active, f.request->>'URL', f.poll_interval_ns, s.code
		FROM providers p JOIN logins l ON l.provider_id=p.id JOIN fetchers f ON f.provider_id=p.id
		CROSS JOIN symbols s WHERE f.id=$1 AND s.id=$2`, otherFetcherID, symbolID).
		Scan(&token, &loginActive, &requestURL, &interval, &symbolCode); err != nil || token != "retained" || loginActive ||
		requestURL != "https://example.invalid/quotes" || interval != 5000000000 || symbolCode != "GOLD_GRAM" {
		t.Fatalf("migration changed source authentication, request or catalog: %v", err)
	}
	if applied, err := migrator.UpTo(ctx, 9); err != nil || len(applied) != 1 {
		t.Fatalf("reapply extractor migration: %+v, %v", applied, err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM extractors").Scan(&count); err != nil || count != 0 {
		t.Fatalf("reapply must not seed extractors: count=%d error=%v", count, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("migration retained a pooled connection")
	}
}
