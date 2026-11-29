//go:build integration

package services_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oapi-codegen/nullable"

	extractorservice "github.com/PapilioVPN/price-api/internal/modules/sources/extractors/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
	extractorpg "github.com/PapilioVPN/price-api/internal/modules/sources/extractors/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func extractorFixture(t *testing.T) (context.Context, *pgxpool.Pool, *testutil.QueryCounter, domain.CreateInput) {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	var providerID, fetcherID, symbolID int64
	if err := pool.QueryRow(ctx, `WITH g AS (
 INSERT INTO source_groups (title, code) VALUES ('Suppliers', 'SUPPLIER') RETURNING id
 ) INSERT INTO providers (group_id, title, code, credentials)
 SELECT id, 'Provider', 'PROVIDER', '{"token":"retained"}'::jsonb FROM g RETURNING id`).Scan(&providerID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO logins (provider_id, is_active) VALUES ($1, false)", providerID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO fetchers (provider_id, title, code, request, poll_interval_ns)
 VALUES ($1, 'Quotes', 'QUOTES', '{"Method":"GET","URL":"https://example.invalid/quotes","Timeout":1000000000}', 5000000000)
 RETURNING id`, providerID).Scan(&fetcherID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `WITH a AS (
 INSERT INTO assets (title, code) VALUES ('Gold', 'GOLD') RETURNING id
 ) INSERT INTO symbols (asset_id, title, code, currency)
 SELECT id, 'Gold gram', 'GOLD_GRAM', 'rial' FROM a RETURNING id`).Scan(&symbolID); err != nil {
		t.Fatal(err)
	}
	input := domain.CreateInput{FetcherID: fetcherID, SymbolID: symbolID, Title: "نگاشت طلا", Code: "Quotes/% +?", Format: domain.FormatJSON,
		Fields: domain.Fields{
			Price:     &domain.Field{Path: "$.gold.price", OnMissing: domain.MissingError},
			BuyPrice:  &domain.Field{Path: "$.gold.buy", OnMissing: domain.MissingMarketClosed},
			SellPrice: &domain.Field{Path: "$.gold.sell", OnMissing: domain.MissingError},
			Fee:       &domain.Field{Path: "$.gold.fee", OnMissing: domain.MissingOmit},
		}}
	counter.Count.Store(0)
	return ctx, pool, counter, input
}

func assertQueries(t *testing.T, pool *pgxpool.Pool, counter *testutil.QueryCounter, want int64) {
	t.Helper()
	if got := counter.Count.Load(); got != want || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("queries=%d want=%d acquired=%d", got, want, pool.Stat().AcquiredConns())
	}
}

func TestExtractorSingleServiceLifecycle(t *testing.T) {
	ctx, pool, counter, input := extractorFixture(t)
	service := extractorservice.Single{Repository: extractorpg.Repository{DB: pool}}
	created, err := service.Create(ctx, input)
	if err != nil || !created.IsActive || created.Code != input.Code || created.Title != input.Title || created.FetcherID != input.FetcherID || created.SymbolID != input.SymbolID ||
		created.Format != input.Format || !reflect.DeepEqual(created.Fields, input.Fields) {
		t.Fatalf("create lost defaults or mapping configuration: %+v, %v", created, err)
	}
	assertQueries(t, pool, counter, 1)
	for _, read := range []func() (domain.Extractor, error){
		func() (domain.Extractor, error) { return service.GetByID(ctx, created.ID) },
		func() (domain.Extractor, error) { return service.GetByCode(ctx, created.Code) },
	} {
		counter.Count.Store(0)
		got, err := read()
		if err != nil || !reflect.DeepEqual(got, created) {
			t.Fatalf("read changed configuration: %+v, %v", got, err)
		}
		assertQueries(t, pool, counter, 1)
	}
	counter.Count.Store(0)
	updated, err := service.Update(ctx, created.ID, domain.Changes{
		IsActive: nullable.NewNullableWithValue(false), Title: nullable.NewNullableWithValue("Updated"),
	})
	if err != nil || updated.IsActive || updated.Title != "Updated" || updated.Format != created.Format ||
		updated.FetcherID != created.FetcherID || updated.SymbolID != created.SymbolID || updated.Code != created.Code || !updated.CreatedAt.Equal(created.CreatedAt) ||
		!reflect.DeepEqual(updated.Fields, created.Fields) {
		t.Fatalf("patch lost false, omitted fields or identity: %+v, %v", updated, err)
	}
	assertQueries(t, pool, counter, 1)
	replacement := domain.Fields{Price: &domain.Field{Path: "/quotes/gold/@price", OnMissing: domain.MissingError}}
	counter.Count.Store(0)
	updated, err = service.Update(ctx, created.ID, domain.Changes{Format: nullable.NewNullableWithValue(domain.FormatXML), Fields: nullable.NewNullableWithValue(replacement)})
	if err != nil || updated.IsActive || updated.Format != domain.FormatXML || !reflect.DeepEqual(updated.Fields, replacement) {
		t.Fatalf("whole mapping replacement lost clearing/omission: %+v, %v", updated, err)
	}
	assertQueries(t, pool, counter, 1)
	input.Code, input.IsActive = "INACTIVE", nullable.NewNullableWithValue(false)
	inactive, err := service.Create(ctx, input)
	if err != nil || inactive.IsActive {
		t.Fatalf("explicit false replaced by default: %+v, %v", inactive, err)
	}
	counter.Count.Store(0)
	deleted, err := service.Delete(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(deleted, updated) {
		t.Fatalf("delete lost removed state: %+v, %v", deleted, err)
	}
	assertQueries(t, pool, counter, 1)
	for _, read := range []func() error{
		func() error { _, err := service.GetByID(ctx, created.ID); return err },
		func() error { _, err := service.GetByCode(ctx, created.Code); return err },
		func() error {
			_, err := service.Update(ctx, created.ID, domain.Changes{Title: nullable.NewNullableWithValue("Missing")})
			return err
		},
		func() error { _, err := service.Delete(ctx, created.ID); return err },
	} {
		counter.Count.Store(0)
		if err := read(); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("missing record lost required-record error: %v", err)
		}
		assertQueries(t, pool, counter, 1)
	}
	var token string
	var loginCount int
	if err := pool.QueryRow(ctx, `SELECT p.credentials ->> 'token', (SELECT count(*) FROM logins WHERE provider_id=p.id AND NOT is_active)
 FROM providers p JOIN fetchers f ON f.provider_id=p.id WHERE f.id=$1`,
		input.FetcherID).Scan(&token, &loginCount); err != nil || token != "retained" || loginCount != 1 {
		t.Fatalf("configuration service changed provider authentication: %v", err)
	}
}

func TestExtractorServiceErrorsTransactionsAndCancellation(t *testing.T) {
	ctx, pool, counter, input := extractorFixture(t)
	service := extractorservice.Single{Repository: extractorpg.Repository{DB: pool}}
	created, err := service.Create(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	_, err = service.Create(ctx, input)
	var native *pgconn.PgError
	if !errors.Is(err, domain.ErrCodeConflict) || !errors.As(err, &native) || native.Code != "23505" {
		t.Fatalf("conflict lost native cause: %v", err)
	}
	assertQueries(t, pool, counter, 1)
	missing := input
	missing.FetcherID, missing.Code = 999999, "ORPHAN"
	counter.Count.Store(0)
	_, err = service.Create(ctx, missing)
	if !errors.Is(err, domain.ErrFetcherNotFound) || !errors.As(err, &native) || native.Code != "23503" {
		t.Fatalf("parent error lost native cause: %v", err)
	}
	assertQueries(t, pool, counter, 1)
	missing = input
	missing.SymbolID, missing.Code = 999999, "MISSING_SYMBOL"
	counter.Count.Store(0)
	_, err = service.Create(ctx, missing)
	if !errors.Is(err, domain.ErrSymbolNotFound) || !errors.As(err, &native) || native.ConstraintName != "extractors_symbol_id_fkey" {
		t.Fatalf("symbol error lost cause: %v", err)
	}
	assertQueries(t, pool, counter, 1)
	abort := errors.New("abort changes")
	for code, rollback := range map[string]bool{"ROLLBACK": true, "COMMIT": false} {
		input.Code = code
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			owned := extractorservice.Single{Repository: extractorpg.Repository{DB: tx}}
			got, err := owned.Create(ctx, input)
			if err != nil {
				return err
			}
			if _, err := owned.Update(ctx, got.ID, domain.Changes{Title: nullable.NewNullableWithValue("Changed")}); err != nil {
				return err
			}
			if rollback {
				return abort
			}
			return nil
		})
		if rollback && !errors.Is(err, abort) || !rollback && err != nil {
			t.Fatalf("caller transaction: %v", err)
		}
		got, err := service.GetByCode(ctx, code)
		if rollback && !errors.Is(err, domain.ErrNotFound) || !rollback && (err != nil || got.Title != "Changed") {
			t.Fatalf("caller completion ignored: %+v, %v", got, err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	input.Code = "CANCELED"
	for _, call := range []func() error{
		func() error { _, err := service.Create(canceled, input); return err },
		func() error { _, err := service.GetByID(canceled, created.ID); return err },
		func() error { _, err := service.GetByCode(canceled, created.Code); return err },
		func() error {
			_, err := service.Update(canceled, created.ID, domain.Changes{Title: nullable.NewNullableWithValue("Canceled")})
			return err
		},
		func() error { _, err := service.Delete(canceled, created.ID); return err },
	} {
		if err := call(); !errors.Is(err, context.Canceled) {
			t.Fatalf("service lost cancellation: %v", err)
		}
	}
	if _, err := service.GetByCode(ctx, input.Code); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("canceled insert persisted: %v", err)
	}
	if got, err := service.GetByID(ctx, created.ID); err != nil || !reflect.DeepEqual(got, created) {
		t.Fatalf("canceled mutation changed state: %+v, %v", got, err)
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE extractors RENAME COLUMN title TO unavailable_title"); err != nil {
		t.Fatal(err)
	}
	_, err = service.GetByID(ctx, created.ID)
	if !errors.As(err, &native) || native.Code != "42703" || errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("storage failure was hidden: %v", err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("service retained a connection")
	}
}
