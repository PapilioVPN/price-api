//go:build integration

package postgres_test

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

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
	loginstore "github.com/PapilioVPN/price-api/internal/modules/sources/logins/infra/postgres"
	providerstore "github.com/PapilioVPN/price-api/internal/modules/sources/providers/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func fixture(t *testing.T, size int) (context.Context, *pgxpool.Pool, *testutil.QueryCounter, []int64) {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	rows, err := pool.Query(ctx, `WITH g AS (
		INSERT INTO source_groups (title, code) VALUES ('Test', 'TEST') RETURNING id
	) INSERT INTO providers (group_id, title, code)
		SELECT g.id, 'Provider ' || n, 'PROVIDER_' || n FROM g CROSS JOIN generate_series(1, $1::int) n RETURNING id`, size)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	return ctx, pool, counter, ids
}

func configuration(id int64) domain.Login {
	body := `{"username":{{json .Inputs.username}}}`
	return domain.Login{ProviderID: id, IsActive: true,
		Inputs: map[string]string{"username": "کاربر", "password": "test-only"},
		Steps: []domain.Step{{Code: "login", Request: httpconfig.Request{Method: "POST", URL: "https://example.invalid/login", Body: &body,
			Timeout: 3 * time.Second, Headers: http.Header{"X-Value": {"one", "two"}}, Query: url.Values{"tag": {"a", "b"}}},
			Success: domain.ResponseCondition{StatusCodes: []int{200}}, Capture: []domain.Capture{{Name: "token", Required: true,
				Selector: domain.Selector{Source: domain.ValueJSONPath, Path: "$.token"}}}}},
		Outputs: map[string]string{"Authorization": "Bearer {{.Values.token}}"},
		AutoLogin: domain.AutoLogin{Enabled: true, Triggers: []domain.ResponseCondition{{Checks: []domain.Check{{
			Selector: domain.Selector{Source: domain.ValueJSONPath, Path: "$.token"}, Operator: domain.CompareAbsentOrNull}}}}},
	}
}

func queries(t *testing.T, pool *pgxpool.Pool, counter *testutil.QueryCounter, want int64) {
	t.Helper()
	if counter.Count.Load() != want || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("queries=%d want=%d acquired=%d", counter.Count.Load(), want, pool.Stat().AcquiredConns())
	}
}

func TestLoginStorageLifecycle(t *testing.T) {
	ctx, pool, counter, ids := fixture(t, 1)
	repo := loginstore.Repository{DB: pool}
	providers := providerstore.Repository{DB: pool}
	credentials := map[string]string{"Authorization": "Bearer old-token"}
	if _, err := providers.SetCredentials(ctx, ids[0], credentials); err != nil {
		t.Fatal(err)
	}
	input := configuration(ids[0])
	input.CreatedAt, input.UpdatedAt = time.Unix(1, 0), time.Unix(1, 0)
	counter.Count.Store(0)
	saved, err := repo.Save(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	queries(t, pool, counter, 1)
	if saved.CreatedAt.IsZero() || saved.CreatedAt.Equal(input.CreatedAt) || !saved.CreatedAt.Equal(saved.UpdatedAt) {
		t.Fatal("save did not own timestamps")
	}
	input.CreatedAt, input.UpdatedAt = saved.CreatedAt, saved.UpdatedAt
	if !reflect.DeepEqual(saved, input) {
		t.Fatal("JSONB save changed configuration")
	}
	counter.Count.Store(0)
	got, err := repo.GetByProviderID(ctx, ids[0])
	if err != nil || !reflect.DeepEqual(got, &saved) {
		t.Fatalf("read configuration: %v", err)
	}
	queries(t, pool, counter, 1)
	input.IsActive, input.AutoLogin.Enabled = false, false
	input.Inputs["username"] = "replacement"
	counter.Count.Store(0)
	replaced, err := repo.Save(ctx, input)
	if err != nil || !replaced.CreatedAt.Equal(saved.CreatedAt) || !replaced.UpdatedAt.After(saved.UpdatedAt) {
		t.Fatalf("replace configuration: %v", err)
	}
	queries(t, pool, counter, 1)
	input.CreatedAt, input.UpdatedAt = replaced.CreatedAt, replaced.UpdatedAt
	if !reflect.DeepEqual(replaced, input) {
		t.Fatal("replacement lost inactive state or configuration")
	}
	counter.Count.Store(0)
	deleted, err := repo.Delete(ctx, ids[0])
	if err != nil || !reflect.DeepEqual(deleted, &replaced) {
		t.Fatalf("delete configuration: %v", err)
	}
	queries(t, pool, counter, 1)
	for _, read := range []func() (*domain.Login, error){
		func() (*domain.Login, error) { return repo.GetByProviderID(ctx, ids[0]) },
		func() (*domain.Login, error) { return repo.Delete(ctx, ids[0]) },
	} {
		counter.Count.Store(0)
		if got, err := read(); err != nil || got != nil {
			t.Fatalf("missing configuration: %v", err)
		}
		queries(t, pool, counter, 1)
	}
	if got, err := providers.GetCredentials(ctx, ids[0]); err != nil || got == nil || !reflect.DeepEqual(got.Values, credentials) {
		t.Fatalf("login mutation changed credentials: %v", err)
	}
	empty, err := repo.Save(ctx, domain.Login{ProviderID: ids[0]})
	if err != nil || empty.IsActive || empty.Inputs == nil || empty.Outputs == nil || empty.Steps == nil || len(empty.Steps) != 0 {
		t.Fatalf("empty collections or false lost: %v", err)
	}
	if _, err := repo.Save(ctx, configuration(-1)); !errors.Is(err, domain.ErrProviderNotFound) {
		t.Fatalf("missing provider error: %v", err)
	} else {
		var native *pgconn.PgError
		if !errors.As(err, &native) || native.Code != "23503" {
			t.Fatal("missing provider lost native cause")
		}
	}
}

func TestLoginSetReadsAndErrors(t *testing.T) {
	ctx, pool, counter, ids := fixture(t, 100)
	repo := loginstore.Repository{DB: pool}
	if _, err := pool.Exec(ctx, `INSERT INTO logins (provider_id, is_active) SELECT id, FALSE FROM providers`); err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 10, 100} {
		counter.Count.Store(0)
		set := append(append([]int64{}, ids[:size]...), ids[0], -1)
		got, err := repo.GetByProviderIDs(ctx, set)
		if err != nil || len(got) != size {
			t.Fatalf("set size %d: count=%d error=%v", size, len(got), err)
		}
		seen := make(map[int64]bool)
		for _, login := range got {
			if login.IsActive || seen[login.ProviderID] {
				t.Fatal("inactive or unique result lost")
			}
			seen[login.ProviderID] = true
		}
		for _, id := range ids[:size] {
			if !seen[id] {
				t.Fatal("missing requested login")
			}
		}
		queries(t, pool, counter, 1)
	}
	counter.Count.Store(0)
	if got, err := repo.GetByProviderIDs(ctx, nil); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty set: %v", err)
	}
	queries(t, pool, counter, 0)
	counter.Count.Store(0)
	if got, err := repo.GetByProviderIDs(ctx, []int64{-1}); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("absent set: %v", err)
	}
	queries(t, pool, counter, 1)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, operation := range []func() error{
		func() error { _, err := repo.Save(canceled, configuration(ids[0])); return err },
		func() error { _, err := repo.GetByProviderID(canceled, ids[0]); return err },
		func() error { _, err := repo.GetByProviderIDs(canceled, ids); return err },
		func() error { _, err := repo.Delete(canceled, ids[0]); return err },
	} {
		if err := operation(); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation lost: %v", err)
		}
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE logins RENAME COLUMN steps TO unavailable_steps"); err != nil {
		t.Fatal(err)
	}
	for _, operation := range []func() error{
		func() error { _, err := repo.GetByProviderID(ctx, ids[0]); return err },
		func() error { _, err := repo.GetByProviderIDs(ctx, ids); return err },
		func() error { _, err := repo.Save(ctx, configuration(ids[0])); return err },
		func() error { _, err := repo.Delete(ctx, ids[0]); return err },
	} {
		var native *pgconn.PgError
		if err := operation(); !errors.As(err, &native) || native.Code != "42703" || errors.Is(err, domain.ErrProviderNotFound) {
			t.Fatalf("storage error changed: %v", err)
		}
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("failed operation retained a connection")
	}
}

func TestLoginAndCredentialsShareCallerTransaction(t *testing.T) {
	ctx, pool, _, ids := fixture(t, 1)
	logins, providers := loginstore.Repository{DB: pool}, providerstore.Repository{DB: pool}
	abort := errors.New("abort login changes")
	for _, rollback := range []bool{true, false} {
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			ownedLogins, ownedProviders := loginstore.Repository{DB: tx}, providerstore.Repository{DB: tx}
			if _, err := ownedLogins.Save(ctx, configuration(ids[0])); err != nil {
				return err
			}
			if _, err := ownedProviders.SetCredentials(ctx, ids[0], map[string]string{"token": "committed"}); err != nil {
				return err
			}
			if login, err := ownedLogins.GetByProviderID(ctx, ids[0]); err != nil || login == nil {
				t.Fatalf("transaction cannot read login: %v", err)
			}
			if credentials, err := ownedProviders.GetCredentials(ctx, ids[0]); err != nil || credentials == nil || credentials.Values["token"] != "committed" {
				t.Fatalf("transaction cannot read credentials: %v", err)
			}
			if rollback {
				return abort
			}
			return nil
		})
		if rollback && !errors.Is(err, abort) || !rollback && err != nil {
			t.Fatalf("caller transaction: %v", err)
		}
		login, loginErr := logins.GetByProviderID(ctx, ids[0])
		credentials, credentialsErr := providers.GetCredentials(ctx, ids[0])
		if loginErr != nil || credentialsErr != nil || credentials == nil || rollback && (login != nil || credentials.Values != nil) || !rollback && (login == nil || credentials.Values["token"] != "committed") {
			t.Fatal("caller transaction outcome was not preserved")
		}
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("transaction retained a connection")
	}
}
