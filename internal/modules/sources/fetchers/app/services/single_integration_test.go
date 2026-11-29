//go:build integration

package services_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oapi-codegen/nullable"

	fetcherservice "github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/domain"
	fetcherpg "github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func fetcherFixture(t *testing.T) (context.Context, *pgxpool.Pool, *testutil.QueryCounter, domain.CreateInput) {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	var providerID int64
	if err := pool.QueryRow(ctx, `WITH g AS (
		INSERT INTO source_groups (title, code) VALUES ('Suppliers', 'SUPPLIER') RETURNING id
	) INSERT INTO providers (group_id, title, code, credentials)
		SELECT id, 'Provider', 'PROVIDER', '{"token":"retained"}'::jsonb FROM g RETURNING id`).Scan(&providerID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO logins (provider_id, is_active) VALUES ($1, false)", providerID); err != nil {
		t.Fatal(err)
	}
	body := `{"token":{{json .Credentials.token}}}`
	input := domain.CreateInput{ProviderID: providerID, Title: "دریافت قیمت", Code: "Quotes/% +?", PollInterval: 5*time.Second + time.Nanosecond,
		Request: httpconfig.Request{Method: "POST", URL: "https://example.invalid/{{path .Credentials.username}}/quotes", Timeout: 750*time.Millisecond + time.Nanosecond,
			Headers: http.Header{"Authorization": {"Bearer {{.Credentials.token}}"}, "Cookie": {"session={{.Credentials.session}}"}, "Content-Type": {"application/json"},
				"X-Value": {"one", "two"}}, Query: url.Values{"market": {"gold", "silver"}}, Body: &body},
	}
	counter.Count.Store(0)
	return ctx, pool, counter, input
}

func assertQueries(t *testing.T, pool *pgxpool.Pool, counter *testutil.QueryCounter, want int64) {
	t.Helper()
	if got := counter.Count.Load(); got != want || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("queries=%d want=%d acquired=%d", got, want, pool.Stat().AcquiredConns())
	}
}

func TestFetcherSingleServiceLifecycle(t *testing.T) {
	ctx, pool, counter, input := fetcherFixture(t)
	service := fetcherservice.Single{Repository: fetcherpg.Repository{DB: pool}}
	created, err := service.Create(ctx, input)
	if err != nil || !created.IsActive || created.Code != input.Code || created.Title != input.Title || created.ProviderID != input.ProviderID ||
		created.PollInterval != input.PollInterval || !reflect.DeepEqual(created.Request, input.Request) {
		t.Fatalf("create lost defaults or request configuration: %+v, %v", created, err)
	}
	assertQueries(t, pool, counter, 1)
	for _, read := range []func() (domain.Fetcher, error){
		func() (domain.Fetcher, error) { return service.GetByID(ctx, created.ID) },
		func() (domain.Fetcher, error) { return service.GetByCode(ctx, created.Code) },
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
		IsActive: nullable.NewNullableWithValue(false), PollInterval: nullable.NewNullableWithValue(2*time.Second + time.Nanosecond),
	})
	if err != nil || updated.IsActive || updated.PollInterval != 2*time.Second+time.Nanosecond || updated.Title != created.Title ||
		updated.ProviderID != created.ProviderID || updated.Code != created.Code || !updated.CreatedAt.Equal(created.CreatedAt) ||
		!reflect.DeepEqual(updated.Request, created.Request) {
		t.Fatalf("patch lost false, precision, omitted fields or identity: %+v, %v", updated, err)
	}
	assertQueries(t, pool, counter, 1)
	replacement := httpconfig.Request{Method: "GET", URL: "https://example.invalid/new", Timeout: time.Second}
	counter.Count.Store(0)
	updated, err = service.Update(ctx, created.ID, domain.Changes{Request: nullable.NewNullableWithValue(replacement)})
	if err != nil || updated.IsActive || !reflect.DeepEqual(updated.Request, replacement) {
		t.Fatalf("whole request replacement lost clearing/omission: %+v, %v", updated, err)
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
	if err := pool.QueryRow(ctx, `SELECT credentials ->> 'token',
		(SELECT count(*) FROM logins WHERE provider_id = $1 AND NOT is_active) FROM providers WHERE id = $1`,
		input.ProviderID).Scan(&token, &loginCount); err != nil || token != "retained" || loginCount != 1 {
		t.Fatalf("configuration service changed provider authentication: %v", err)
	}
}

func TestFetcherServiceErrorsTransactionsAndCancellation(t *testing.T) {
	ctx, pool, counter, input := fetcherFixture(t)
	service := fetcherservice.Single{Repository: fetcherpg.Repository{DB: pool}}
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
	missing.ProviderID, missing.Code = 999999, "ORPHAN"
	counter.Count.Store(0)
	_, err = service.Create(ctx, missing)
	if !errors.Is(err, domain.ErrProviderNotFound) || !errors.As(err, &native) || native.Code != "23503" {
		t.Fatalf("parent error lost native cause: %v", err)
	}
	assertQueries(t, pool, counter, 1)
	abort := errors.New("abort changes")
	for code, rollback := range map[string]bool{"ROLLBACK": true, "COMMIT": false} {
		input.Code = code
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			owned := fetcherservice.Single{Repository: fetcherpg.Repository{DB: tx}}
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
	if _, err := pool.Exec(ctx, "ALTER TABLE fetchers RENAME COLUMN title TO unavailable_title"); err != nil {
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
