//go:build integration

package postgres_test

import (
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/domain"
	"github.com/PapilioVPN/price-api/internal/platform/migrations"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
	"github.com/PapilioVPN/price-api/internal/testutil"
	migrationfiles "github.com/PapilioVPN/price-api/migrations/postgres"
)

func TestFetcherMigrationRoundTrip(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	migrator, err := migrations.Open(pool, migrationfiles.Files)
	if err != nil {
		t.Fatal(err)
	}
	defer migrator.Close()
	if _, err := migrator.UpTo(ctx, 7); err != nil {
		t.Fatal(err)
	}
	var providerID, otherProviderID int64
	if err := pool.QueryRow(ctx, `WITH g AS (
		INSERT INTO source_groups (title, code) VALUES ('Suppliers', 'SUPPLIER') RETURNING id
	) INSERT INTO providers (group_id, title, code, credentials)
		SELECT id, 'Existing provider', 'FIRST', '{"token":"retained"}'::jsonb FROM g RETURNING id`).Scan(&providerID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO providers (group_id, title, code)
		SELECT group_id, 'Other provider', 'SECOND' FROM providers WHERE id = $1 RETURNING id`, providerID).Scan(&otherProviderID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO logins (provider_id, is_active) VALUES ($1, false)", providerID); err != nil {
		t.Fatal(err)
	}
	if applied, err := migrator.UpTo(ctx, 8); err != nil || len(applied) != 1 || applied[0].Source.Version != 8 {
		t.Fatalf("upgrade existing sources: %+v, %v", applied, err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM fetchers").Scan(&count); err != nil || count != 0 {
		t.Fatalf("migration must not seed fetchers: count=%d error=%v", count, err)
	}
	read := func(row pgx.Row) domain.Fetcher {
		t.Helper()
		var value domain.Fetcher
		if err := row.Scan(&value.ID, &value.ProviderID, &value.Title, &value.Code, &value.IsActive,
			&value.Request, &value.PollInterval, &value.CreatedAt, &value.UpdatedAt); err != nil {
			t.Fatal(err)
		}
		return value
	}
	body := `{"token":{{json .Credentials.token}}}`
	want := domain.Fetcher{ProviderID: providerID, Title: "دریافت قیمت", Code: "QUOTES", IsActive: true,
		PollInterval: 5*time.Second + time.Nanosecond,
		Request: httpconfig.Request{Method: http.MethodPost,
			URL:     "https://example.invalid/{{path .Credentials.username}}/quotes",
			Timeout: 750 * time.Millisecond,
			Headers: http.Header{"Authorization": {"Bearer {{.Credentials.token}}"},
				"Content-Type": {"application/json"}, "Cookie": {"session={{.Credentials.session}}"},
				"X-Value": {"one", "two"}},
			Query: url.Values{"token": {"{{.Credentials.token}}"}, "market": {"gold", "silver"}}, Body: &body},
	}
	got := read(pool.QueryRow(ctx, `INSERT INTO fetchers (provider_id, title, code, request, poll_interval_ns)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, provider_id, title, code, is_active, request, poll_interval_ns, created_at, updated_at`,
		want.ProviderID, want.Title, want.Code, want.Request, int64(want.PollInterval)))
	want.ID, want.CreatedAt, want.UpdatedAt = got.ID, got.CreatedAt, got.UpdatedAt
	if got.ID <= 0 || got.CreatedAt.IsZero() || !got.CreatedAt.Equal(got.UpdatedAt) || !reflect.DeepEqual(got, want) {
		t.Fatal("fetcher JSONB round trip lost request templates, repeated values, duration precision or defaults")
	}
	// One provider can own independent requests, including exact case-sensitive codes.
	second := read(pool.QueryRow(ctx, `INSERT INTO fetchers (provider_id, title, code, is_active, request, poll_interval_ns)
		VALUES ($1, 'Other request', 'quotes', false, $2, $3)
		RETURNING id, provider_id, title, code, is_active, request, poll_interval_ns, created_at, updated_at`,
		providerID, httpconfig.Request{Method: http.MethodGet, URL: "https://example.invalid/other", Timeout: time.Second},
		int64(2*time.Second)))
	if second.ID == got.ID || second.IsActive || second.Request.Body != nil || second.PollInterval != 2*time.Second {
		t.Fatal("independent request lost its identity, inactive state, absent body or interval")
	}
	_, err = pool.Exec(ctx, `INSERT INTO fetchers (provider_id, title, code, request, poll_interval_ns)
		VALUES ($1, 'Duplicate', $2, $3, $4)`, otherProviderID, want.Code, want.Request, int64(want.PollInterval))
	var conflict *pgconn.PgError
	if !errors.As(err, &conflict) || conflict.Code != "23505" || conflict.ConstraintName != "fetchers_code_key" {
		t.Fatalf("duplicate fetcher code must conflict: %v", err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO fetchers (provider_id, title, code, request, poll_interval_ns)
		VALUES (-1, 'Orphan', 'ORPHAN', $1, $2)`, want.Request, int64(want.PollInterval))
	var missing *pgconn.PgError
	if !errors.As(err, &missing) || missing.Code != "23503" || missing.ConstraintName != "fetchers_provider_id_fkey" {
		t.Fatalf("orphan fetcher allowed: %v", err)
	}
	if applied, err := migrator.UpTo(ctx, 8); err != nil || len(applied) != 0 {
		t.Fatalf("repeat migration: %+v, %v", applied, err)
	}
	preserved := read(pool.QueryRow(ctx, `SELECT id, provider_id, title, code, is_active,
		request, poll_interval_ns, created_at, updated_at FROM fetchers WHERE id = $1`, got.ID))
	if !reflect.DeepEqual(preserved, got) {
		t.Fatal("repeat migration changed an existing fetcher")
	}
	var token string
	if err := pool.QueryRow(ctx, "SELECT credentials ->> 'token' FROM providers WHERE id = $1", providerID).Scan(&token); err != nil || token != "retained" {
		t.Fatalf("migration changed provider credentials: %v", err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM logins WHERE provider_id = $1 AND NOT is_active", providerID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("migration changed login configuration: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO fetchers (provider_id, title, code, request, poll_interval_ns)
		VALUES ($1, 'Retained request', 'RETAINED', $2, $3)`, otherProviderID, want.Request, int64(want.PollInterval)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM providers WHERE id = $1", otherProviderID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM fetchers").Scan(&count); err != nil || count != 2 {
		t.Fatalf("provider deletion must remove only its fetchers: count=%d error=%v", count, err)
	}
	if down, err := migrator.Down(ctx); err != nil || down.Source.Version != 8 {
		t.Fatalf("down fetcher migration: %+v, %v", down, err)
	}
	var table *string
	if err := pool.QueryRow(ctx, "SELECT to_regclass('fetchers')::text").Scan(&table); err != nil || table != nil {
		t.Fatalf("down left fetchers: %v", err)
	}
	if err := pool.QueryRow(ctx, "SELECT credentials ->> 'token' FROM providers WHERE id = $1", providerID).Scan(&token); err != nil || token != "retained" {
		t.Fatalf("down changed provider credentials: %v", err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM logins WHERE provider_id = $1 AND NOT is_active", providerID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("down changed login configuration: %v", err)
	}
	if applied, err := migrator.UpTo(ctx, 8); err != nil || len(applied) != 1 {
		t.Fatalf("reapply fetcher migration: %+v, %v", applied, err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM fetchers").Scan(&count); err != nil || count != 0 {
		t.Fatalf("reapply must not seed fetchers: count=%d error=%v", count, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("migration retained a pooled connection")
	}
}
