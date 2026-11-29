//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
	extractorstore "github.com/PapilioVPN/price-api/internal/modules/sources/extractors/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func extractorFixture(t *testing.T) (context.Context, *pgxpool.Pool, extractorstore.Repository, *testutil.QueryCounter, int64, int64) {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	var providerID, fetcherID, symbolID int64
	if err := pool.QueryRow(ctx, `WITH g AS (
  INSERT INTO source_groups (title, code) VALUES ('Domestic', 'DOMESTIC') RETURNING id
 ) INSERT INTO providers (group_id, title, code, credentials)
 SELECT id, 'Provider', 'PROVIDER', '{"token":"retained"}'::jsonb FROM g RETURNING id`).Scan(&providerID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO logins (provider_id, is_active) VALUES ($1, false)", providerID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO fetchers (provider_id, title, code, request, poll_interval_ns)
 VALUES ($1, 'Request', 'REQUEST', '{"Method":"GET","URL":"https://example.invalid/quotes","Timeout":1000000000}', 5000000000)
 RETURNING id`, providerID).Scan(&fetcherID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `WITH a AS (
 INSERT INTO assets (title, code) VALUES ('Gold', 'GOLD') RETURNING id
 ) INSERT INTO symbols (asset_id, title, code, currency)
 SELECT id, 'Gold gram', 'GOLD_GRAM', 'rial' FROM a RETURNING id`).Scan(&symbolID); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	return ctx, pool, extractorstore.Repository{DB: pool}, counter, fetcherID, symbolID
}

func assertQueries(t *testing.T, pool *pgxpool.Pool, counter *testutil.QueryCounter, want int64) {
	t.Helper()
	if got := counter.Count.Load(); got != want || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("queries=%d want=%d acquired=%d", got, want, pool.Stat().AcquiredConns())
	}
}

func extractorProfile() domain.Profile {
	return domain.Profile{Title: "نگاشت قیمت", IsActive: true, Format: domain.FormatJSON, Fields: domain.Fields{
		Price:     &domain.Field{Path: "$.gold.price", OnMissing: domain.MissingError},
		BuyPrice:  &domain.Field{Path: "$.gold.buy", OnMissing: domain.MissingMarketClosed},
		SellPrice: &domain.Field{Path: "$.gold.sell", OnMissing: domain.MissingError},
		Fee:       &domain.Field{Path: "$.gold.fee", OnMissing: domain.MissingOmit},
	}}
}

func TestExtractorCRUDAndPatch(t *testing.T) {
	ctx, pool, repo, counter, fetcherID, symbolID := extractorFixture(t)
	profile := extractorProfile()
	created, err := repo.Create(ctx, fetcherID, symbolID, "Quotes/%+ ?", profile)
	if err != nil || created.ID <= 0 || created.FetcherID != fetcherID || created.SymbolID != symbolID || created.Code != "Quotes/%+ ?" ||
		created.Title != profile.Title || !created.IsActive || created.Format != profile.Format || !reflect.DeepEqual(created.Fields, profile.Fields) || created.CreatedAt.IsZero() || !created.CreatedAt.Equal(created.UpdatedAt) {
		t.Fatalf("create lost configuration: %+v, %v", created, err)
	}
	assertQueries(t, pool, counter, 1)
	for _, read := range []func() (*domain.Extractor, error){
		func() (*domain.Extractor, error) { return repo.GetByID(ctx, created.ID) },
		func() (*domain.Extractor, error) { return repo.GetByCode(ctx, created.Code) },
	} {
		counter.Count.Store(0)
		got, err := read()
		if err != nil || !reflect.DeepEqual(got, &created) {
			t.Fatalf("read lost mapping data: %+v, %v", got, err)
		}
		assertQueries(t, pool, counter, 1)
	}
	profile.Title = "Updated"
	counter.Count.Store(0)
	updated, err := repo.Update(ctx, created.ID, profile)
	if err != nil || updated == nil || updated.FetcherID != fetcherID || updated.SymbolID != symbolID || updated.Code != created.Code ||
		updated.Title != profile.Title || updated.Format != profile.Format || !updated.IsActive ||
		!reflect.DeepEqual(updated.Fields, profile.Fields) || !updated.CreatedAt.Equal(created.CreatedAt) || !updated.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("update lost configuration or identity: %+v, %v", updated, err)
	}
	assertQueries(t, pool, counter, 1)
	counter.Count.Store(0)
	patched, err := repo.Patch(ctx, created.ID, domain.Changes{
		IsActive: nullable.NewNullableWithValue(false), Format: nullable.NewNullableWithValue(domain.FormatXML),
	})
	if err != nil || patched == nil || patched.IsActive || patched.Format != domain.FormatXML ||
		patched.Title != updated.Title || !reflect.DeepEqual(patched.Fields, updated.Fields) ||
		patched.FetcherID != created.FetcherID || patched.SymbolID != created.SymbolID || patched.Code != created.Code || !patched.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("patch lost omission, false or format: %+v, %v", patched, err)
	}
	assertQueries(t, pool, counter, 1)
	replacement := domain.Fields{Price: &domain.Field{Path: "/quotes/gold/@price", OnMissing: domain.MissingError}}
	counter.Count.Store(0)
	patched, err = repo.Patch(ctx, created.ID, domain.Changes{
		Title: nullable.NewNullableWithValue("New mapping"), Fields: nullable.NewNullableWithValue(replacement),
	})
	if err != nil || patched == nil || patched.Title != "New mapping" || patched.IsActive ||
		patched.Format != domain.FormatXML || !reflect.DeepEqual(patched.Fields, replacement) {
		t.Fatalf("whole-mapping replacement retained removed fields: %+v, %v", patched, err)
	}
	assertQueries(t, pool, counter, 1)
	counter.Count.Store(0)
	deleted, err := repo.Delete(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(deleted, patched) {
		t.Fatalf("delete lost removed state: %+v, %v", deleted, err)
	}
	assertQueries(t, pool, counter, 1)
	var token string
	var loginCount int
	if err := pool.QueryRow(ctx, `SELECT p.credentials ->> 'token', (SELECT count(*) FROM logins WHERE provider_id=p.id AND NOT is_active)
 FROM providers p JOIN fetchers f ON f.provider_id=p.id WHERE f.id=$1`,
		fetcherID).Scan(&token, &loginCount); err != nil || token != "retained" || loginCount != 1 {
		t.Fatalf("extractor writes changed source authentication: %v", err)
	}
	if got, err := repo.GetByID(ctx, created.ID); err != nil || got != nil {
		t.Fatalf("deleted extractor remains: %+v, %v", got, err)
	}
}

func TestExtractorMissingRecordsAndWriteErrors(t *testing.T) {
	ctx, pool, repo, counter, fetcherID, symbolID := extractorFixture(t)
	profile := extractorProfile()
	for name, read := range map[string]func() (*domain.Extractor, error){
		"ID":     func() (*domain.Extractor, error) { return repo.GetByID(ctx, -1) },
		"code":   func() (*domain.Extractor, error) { return repo.GetByCode(ctx, "missing") },
		"update": func() (*domain.Extractor, error) { return repo.Update(ctx, -1, profile) },
		"patch": func() (*domain.Extractor, error) {
			return repo.Patch(ctx, -1, domain.Changes{Title: nullable.NewNullableWithValue("Missing")})
		},
		"delete": func() (*domain.Extractor, error) { return repo.Delete(ctx, -1) },
	} {
		counter.Count.Store(0)
		if got, err := read(); err != nil || got != nil {
			t.Fatalf("missing %s: %+v, %v", name, got, err)
		}
		assertQueries(t, pool, counter, 1)
	}
	created, err := repo.Create(ctx, fetcherID, symbolID, "QUOTES", profile)
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.Create(ctx, fetcherID, symbolID, "QUOTES", profile)
	var native *pgconn.PgError
	if !errors.Is(err, domain.ErrCodeConflict) || !errors.As(err, &native) || native.ConstraintName != "extractors_code_key" {
		t.Fatalf("code conflict lost native cause: %v", err)
	}
	if _, err := repo.Create(ctx, fetcherID, symbolID, "quotes", profile); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.GetByCode(ctx, "Quotes"); err != nil || got != nil {
		t.Fatalf("code lookup is not exact: %+v, %v", got, err)
	}
	counter.Count.Store(0)
	_, err = repo.Create(ctx, -1, symbolID, "ORPHAN", profile)
	if !errors.Is(err, domain.ErrFetcherNotFound) || !errors.As(err, &native) || native.ConstraintName != "extractors_fetcher_id_fkey" {
		t.Fatalf("parent failure lost native cause: %v", err)
	}
	assertQueries(t, pool, counter, 1)
	counter.Count.Store(0)
	_, err = repo.Create(ctx, fetcherID, -1, "ORPHAN_SYMBOL", profile)
	if !errors.Is(err, domain.ErrSymbolNotFound) || !errors.As(err, &native) || native.ConstraintName != "extractors_symbol_id_fkey" {
		t.Fatalf("symbol failure lost native cause: %v", err)
	}
	assertQueries(t, pool, counter, 1)
	_, err = repo.Create(ctx, fetcherID, symbolID, strings.Repeat("X", 56), profile)
	if !errors.As(err, &native) || native.Code != "22001" || errors.Is(err, domain.ErrCodeConflict) {
		t.Fatalf("unrelated storage failure reclassified: %v", err)
	}
	_, err = repo.Patch(ctx, created.ID, domain.Changes{Fields: nullable.NewNullNullable[domain.Fields]()})
	if !errors.As(err, &native) || native.Code != "23502" {
		t.Fatalf("null required mappings were silently accepted: %v", err)
	}
	got, err := repo.GetByID(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(got, &created) {
		t.Fatalf("failed patch changed record: %+v, %v", got, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("failed write retained a connection")
	}
}

func TestExtractorCallerTransaction(t *testing.T) {
	ctx, pool, repo, _, fetcherID, symbolID := extractorFixture(t)
	abort := errors.New("abort changes")
	for code, rollback := range map[string]bool{"ROLLBACK": true, "COMMIT": false} {
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			owned := extractorstore.Repository{DB: tx}
			created, err := owned.Create(ctx, fetcherID, symbolID, code, extractorProfile())
			if err != nil {
				return err
			}
			if _, err := owned.Patch(ctx, created.ID, domain.Changes{Title: nullable.NewNullableWithValue("Changed")}); err != nil {
				return err
			}
			got, err := owned.GetByIDs(ctx, []int64{created.ID})
			if err != nil {
				return err
			}
			if len(got) != 1 || got[0].Title != "Changed" {
				t.Error("transaction cannot read its own changes")
			}
			if rollback {
				return abort
			}
			return nil
		})
		if rollback && !errors.Is(err, abort) || !rollback && err != nil {
			t.Fatalf("transaction: %v", err)
		}
		got, err := repo.GetByCode(ctx, code)
		if err != nil || rollback && got != nil || !rollback && (got == nil || got.Title != "Changed") {
			t.Fatalf("caller completion not respected: %+v, %v", got, err)
		}
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("transaction retained a connection")
	}
}
