//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/domain"
	fetcherstore "github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func fetcherFixture(t *testing.T) (context.Context, *pgxpool.Pool, fetcherstore.Repository, *testutil.QueryCounter, int64) {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	var providerID int64
	if err := pool.QueryRow(ctx, `WITH g AS (
		INSERT INTO source_groups (title, code) VALUES ('Domestic', 'DOMESTIC') RETURNING id
	) INSERT INTO providers (group_id, title, code, credentials)
		SELECT id, 'Provider', 'PROVIDER', '{"token":"retained"}'::jsonb FROM g RETURNING id`).Scan(&providerID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO logins (provider_id, is_active) VALUES ($1, false)", providerID); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	return ctx, pool, fetcherstore.Repository{DB: pool}, counter, providerID
}

func assertQueries(t *testing.T, pool *pgxpool.Pool, counter *testutil.QueryCounter, want int64) {
	t.Helper()
	if got := counter.Count.Load(); got != want || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("queries=%d want=%d acquired=%d", got, want, pool.Stat().AcquiredConns())
	}
}

func fetcherProfile() domain.Profile {
	body := `{"token":{{json .Credentials.token}}}`
	return domain.Profile{Title: "دریافت قیمت", IsActive: true, PollInterval: 5*time.Second + time.Nanosecond,
		Request: httpconfig.Request{Method: http.MethodPost, URL: "https://example.invalid/{{path .Credentials.username}}/quotes",
			Timeout: 750*time.Millisecond + time.Nanosecond, Body: &body,
			Headers: http.Header{"Authorization": {"Bearer {{.Credentials.token}}"}, "Cookie": {"session={{.Credentials.session}}"},
				"Content-Type": {"application/json"}, "X-Value": {"one", "two"}},
			Query: url.Values{"market": {"gold", "silver"}, "token": {"{{.Credentials.token}}"}}},
	}
}

func TestFetcherCRUDAndPatch(t *testing.T) {
	ctx, pool, repo, counter, providerID := fetcherFixture(t)
	profile := fetcherProfile()
	created, err := repo.Create(ctx, providerID, "Quotes/%+ ?", profile)
	if err != nil || created.ID <= 0 || created.ProviderID != providerID || created.Code != "Quotes/%+ ?" ||
		created.Title != profile.Title || !created.IsActive || !reflect.DeepEqual(created.Request, profile.Request) ||
		created.PollInterval != profile.PollInterval || created.CreatedAt.IsZero() || !created.CreatedAt.Equal(created.UpdatedAt) {
		t.Fatalf("create lost configuration: %+v, %v", created, err)
	}
	assertQueries(t, pool, counter, 1)
	for _, read := range []func() (*domain.Fetcher, error){
		func() (*domain.Fetcher, error) { return repo.GetByID(ctx, created.ID) },
		func() (*domain.Fetcher, error) { return repo.GetByCode(ctx, created.Code) },
	} {
		counter.Count.Store(0)
		got, err := read()
		if err != nil || !reflect.DeepEqual(got, &created) {
			t.Fatalf("read lost request data: %+v, %v", got, err)
		}
		assertQueries(t, pool, counter, 1)
	}
	profile.Title, profile.PollInterval = "Updated", 3*time.Second
	counter.Count.Store(0)
	updated, err := repo.Update(ctx, created.ID, profile)
	if err != nil || updated == nil || updated.ProviderID != providerID || updated.Code != created.Code ||
		updated.Title != profile.Title || updated.PollInterval != profile.PollInterval || !updated.IsActive ||
		!reflect.DeepEqual(updated.Request, profile.Request) || !updated.CreatedAt.Equal(created.CreatedAt) || !updated.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("update lost configuration or identity: %+v, %v", updated, err)
	}
	assertQueries(t, pool, counter, 1)
	counter.Count.Store(0)
	patched, err := repo.Patch(ctx, created.ID, domain.Changes{
		IsActive: nullable.NewNullableWithValue(false), PollInterval: nullable.NewNullableWithValue(2*time.Second + time.Nanosecond),
	})
	if err != nil || patched == nil || patched.IsActive || patched.PollInterval != 2*time.Second+time.Nanosecond ||
		patched.Title != updated.Title || !reflect.DeepEqual(patched.Request, updated.Request) ||
		patched.ProviderID != created.ProviderID || patched.Code != created.Code || !patched.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("patch lost omission, false or duration precision: %+v, %v", patched, err)
	}
	assertQueries(t, pool, counter, 1)
	replacement := httpconfig.Request{Method: http.MethodGet, URL: "https://example.invalid/new", Timeout: time.Second}
	counter.Count.Store(0)
	patched, err = repo.Patch(ctx, created.ID, domain.Changes{
		Title: nullable.NewNullableWithValue("New request"), Request: nullable.NewNullableWithValue(replacement),
	})
	if err != nil || patched == nil || patched.Title != "New request" || patched.IsActive ||
		patched.PollInterval != 2*time.Second+time.Nanosecond || !reflect.DeepEqual(patched.Request, replacement) {
		t.Fatalf("whole-request replacement retained old headers/query/body: %+v, %v", patched, err)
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
	if err := pool.QueryRow(ctx, `SELECT credentials ->> 'token',
		(SELECT count(*) FROM logins WHERE provider_id = $1 AND NOT is_active) FROM providers WHERE id = $1`,
		providerID).Scan(&token, &loginCount); err != nil || token != "retained" || loginCount != 1 {
		t.Fatalf("fetcher writes changed provider authentication: %v", err)
	}
	if got, err := repo.GetByID(ctx, created.ID); err != nil || got != nil {
		t.Fatalf("deleted fetcher remains: %+v, %v", got, err)
	}
}

func TestFetcherMissingRecordsAndWriteErrors(t *testing.T) {
	ctx, pool, repo, counter, providerID := fetcherFixture(t)
	profile := fetcherProfile()
	for name, read := range map[string]func() (*domain.Fetcher, error){
		"ID":     func() (*domain.Fetcher, error) { return repo.GetByID(ctx, -1) },
		"code":   func() (*domain.Fetcher, error) { return repo.GetByCode(ctx, "missing") },
		"update": func() (*domain.Fetcher, error) { return repo.Update(ctx, -1, profile) },
		"patch": func() (*domain.Fetcher, error) {
			return repo.Patch(ctx, -1, domain.Changes{Title: nullable.NewNullableWithValue("Missing")})
		},
		"delete": func() (*domain.Fetcher, error) { return repo.Delete(ctx, -1) },
	} {
		counter.Count.Store(0)
		if got, err := read(); err != nil || got != nil {
			t.Fatalf("missing %s: %+v, %v", name, got, err)
		}
		assertQueries(t, pool, counter, 1)
	}
	created, err := repo.Create(ctx, providerID, "QUOTES", profile)
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.Create(ctx, providerID, "QUOTES", profile)
	var native *pgconn.PgError
	if !errors.Is(err, domain.ErrCodeConflict) || !errors.As(err, &native) || native.ConstraintName != "fetchers_code_key" {
		t.Fatalf("code conflict lost native cause: %v", err)
	}
	if _, err := repo.Create(ctx, providerID, "quotes", profile); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.GetByCode(ctx, "Quotes"); err != nil || got != nil {
		t.Fatalf("code lookup is not exact: %+v, %v", got, err)
	}
	counter.Count.Store(0)
	_, err = repo.Create(ctx, -1, "ORPHAN", profile)
	if !errors.Is(err, domain.ErrProviderNotFound) || !errors.As(err, &native) || native.ConstraintName != "fetchers_provider_id_fkey" {
		t.Fatalf("parent failure lost native cause: %v", err)
	}
	assertQueries(t, pool, counter, 1)
	_, err = repo.Create(ctx, providerID, strings.Repeat("X", 56), profile)
	if !errors.As(err, &native) || native.Code != "22001" || errors.Is(err, domain.ErrCodeConflict) {
		t.Fatalf("unrelated storage failure reclassified: %v", err)
	}
	_, err = repo.Patch(ctx, created.ID, domain.Changes{Request: nullable.NewNullNullable[httpconfig.Request]()})
	if !errors.As(err, &native) || native.Code != "23502" {
		t.Fatalf("null required request was silently accepted: %v", err)
	}
	got, err := repo.GetByID(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(got, &created) {
		t.Fatalf("failed patch changed record: %+v, %v", got, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("failed write retained a connection")
	}
}

func TestFetcherCallerTransaction(t *testing.T) {
	ctx, pool, repo, _, providerID := fetcherFixture(t)
	abort := errors.New("abort changes")
	for code, rollback := range map[string]bool{"ROLLBACK": true, "COMMIT": false} {
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			owned := fetcherstore.Repository{DB: tx}
			created, err := owned.Create(ctx, providerID, code, fetcherProfile())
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
