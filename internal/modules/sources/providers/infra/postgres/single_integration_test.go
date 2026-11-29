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

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
	providerstore "github.com/PapilioVPN/price-api/internal/modules/sources/providers/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func providerFixture(t *testing.T) (context.Context, *pgxpool.Pool, providerstore.Repository, *testutil.QueryCounter, int64) {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	var groupID int64
	if err := pool.QueryRow(ctx, "INSERT INTO source_groups (title, code) VALUES ('Domestic', 'DOMESTIC') RETURNING id").Scan(&groupID); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	return ctx, pool, providerstore.Repository{DB: pool}, counter, groupID
}

func assertQueries(t *testing.T, pool *pgxpool.Pool, counter *testutil.QueryCounter, want int64) {
	t.Helper()
	if got := counter.Count.Load(); got != want {
		t.Fatalf("queries=%d want=%d", got, want)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("repository retained a pooled connection")
	}
}

func TestProviderCRUDAndGroupTransfer(t *testing.T) {
	ctx, pool, repo, counter, groupID := providerFixture(t)
	website, icon, color := "https://example.test", "https://example.test/icon.svg", "#ABCDEF"
	created, err := repo.Create(ctx, "UNION", domain.Profile{GroupID: groupID, Title: "اتحادیه",
		IsActive: true, WebsiteURL: &website, IconURL: &icon, Color: &color})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID <= 0 || created.GroupID != groupID || created.Code != "UNION" || created.Title != "اتحادیه" ||
		!created.IsActive || created.WebsiteURL == nil || *created.WebsiteURL != website ||
		created.IconURL == nil || *created.IconURL != icon || created.Color == nil || *created.Color != color ||
		created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
		t.Fatalf("create lost fields: %+v", created)
	}
	assertQueries(t, pool, counter, 1)
	for _, read := range []func() (*domain.Provider, error){
		func() (*domain.Provider, error) { return repo.GetByID(ctx, created.ID) },
		func() (*domain.Provider, error) { return repo.GetByCode(ctx, created.Code) },
	} {
		counter.Count.Store(0)
		provider, err := read()
		if err != nil || !reflect.DeepEqual(provider, &created) {
			t.Fatalf("read lost fields: %+v, %v", provider, err)
		}
		assertQueries(t, pool, counter, 1)
	}
	var otherGroupID int64
	if err := pool.QueryRow(ctx, "INSERT INTO source_groups (title, code) VALUES ('World', 'WORLD') RETURNING id").Scan(&otherGroupID); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	updated, err := repo.Update(ctx, created.ID, domain.Profile{GroupID: otherGroupID, Title: "Updated"})
	if err != nil || updated == nil {
		t.Fatalf("update: %+v, %v", updated, err)
	}
	if updated.GroupID != otherGroupID || updated.Title != "Updated" || updated.IsActive ||
		updated.WebsiteURL != nil || updated.IconURL != nil || updated.Color != nil ||
		updated.Code != created.Code || !updated.CreatedAt.Equal(created.CreatedAt) || !updated.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("update lost profile values or changed identity: %+v", updated)
	}
	assertQueries(t, pool, counter, 1)
	for id, want := range map[int64]bool{groupID: false, otherGroupID: true} {
		if found, err := repo.ExistsByGroupID(ctx, id); err != nil || found != want {
			t.Fatalf("transfer left wrong group usage: group=%d found=%v error=%v", id, found, err)
		}
	}
	counter.Count.Store(0)
	deleted, err := repo.Delete(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(deleted, updated) {
		t.Fatalf("delete lost removed state: %+v, %v", deleted, err)
	}
	assertQueries(t, pool, counter, 1)
	if got, err := repo.GetByID(ctx, created.ID); err != nil || got != nil {
		t.Fatalf("deleted provider remains: %+v, %v", got, err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM source_groups").Scan(&count); err != nil || count != 2 {
		t.Fatalf("provider deletion affected groups: count=%d error=%v", count, err)
	}
}

func TestProviderPatchPresenceAndTransfer(t *testing.T) {
	ctx, pool, repo, counter, groupID := providerFixture(t)
	var otherGroupID int64
	if err := pool.QueryRow(ctx, "INSERT INTO source_groups (title, code) VALUES ('Other', 'OTHER') RETURNING id").Scan(&otherGroupID); err != nil {
		t.Fatal(err)
	}
	website, icon, color := "https://example.test", "https://example.test/icon.svg", "#ABCDEF"
	created, err := repo.Create(ctx, "SOURCE", domain.Profile{GroupID: groupID, Title: "Original",
		IsActive: true, WebsiteURL: &website, IconURL: &icon, Color: &color})
	if err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	patched, err := repo.Patch(ctx, created.ID, domain.Changes{
		GroupID: nullable.NewNullableWithValue(otherGroupID), IsActive: nullable.NewNullableWithValue(false),
		WebsiteURL: nullable.NewNullNullable[string](), IconURL: nullable.NewNullNullable[string](),
		Color: nullable.NewNullNullable[string](),
	})
	if err != nil || patched == nil {
		t.Fatalf("patch: %+v, %v", patched, err)
	}
	if patched.GroupID != otherGroupID || patched.Title != created.Title || patched.Code != created.Code ||
		patched.IsActive || patched.WebsiteURL != nil || patched.IconURL != nil || patched.Color != nil ||
		!patched.CreatedAt.Equal(created.CreatedAt) || !patched.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("patch lost presence/false/null semantics: %+v", patched)
	}
	assertQueries(t, pool, counter, 1)
	counter.Count.Store(0)
	patched, err = repo.Patch(ctx, created.ID, domain.Changes{
		Title: nullable.NewNullableWithValue("Renamed"), WebsiteURL: nullable.NewNullableWithValue(website),
		IconURL: nullable.NewNullableWithValue(icon), Color: nullable.NewNullableWithValue(color),
	})
	if err != nil || patched == nil || patched.Title != "Renamed" || patched.GroupID != otherGroupID || patched.IsActive ||
		patched.WebsiteURL == nil || *patched.WebsiteURL != website || patched.IconURL == nil || *patched.IconURL != icon ||
		patched.Color == nil || *patched.Color != color {
		t.Fatalf("patch lost supplied or omitted fields: %+v, %v", patched, err)
	}
	assertQueries(t, pool, counter, 1)
}

func TestMissingProvidersAndWriteErrors(t *testing.T) {
	ctx, pool, repo, counter, groupID := providerFixture(t)
	profile := domain.Profile{GroupID: groupID, Title: "Provider"}
	for name, read := range map[string]func() (*domain.Provider, error){
		"ID":     func() (*domain.Provider, error) { return repo.GetByID(ctx, -1) },
		"code":   func() (*domain.Provider, error) { return repo.GetByCode(ctx, "missing") },
		"update": func() (*domain.Provider, error) { return repo.Update(ctx, -1, profile) },
		"patch": func() (*domain.Provider, error) {
			return repo.Patch(ctx, -1, domain.Changes{Title: nullable.NewNullableWithValue("Missing")})
		},
		"delete": func() (*domain.Provider, error) { return repo.Delete(ctx, -1) },
	} {
		counter.Count.Store(0)
		if provider, err := read(); err != nil || provider != nil {
			t.Fatalf("missing %s: %+v, %v", name, provider, err)
		}
		assertQueries(t, pool, counter, 1)
	}
	created, err := repo.Create(ctx, "SOURCE", profile)
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.Create(ctx, "SOURCE", profile)
	var native *pgconn.PgError
	if !errors.Is(err, domain.ErrCodeConflict) || !errors.As(err, &native) || native.Code != "23505" {
		t.Fatalf("conflict lost native cause: %v", err)
	}
	if _, err := repo.Create(ctx, "source", profile); err != nil {
		t.Fatalf("case-distinct code rejected: %v", err)
	}
	if provider, err := repo.GetByCode(ctx, "Source"); err != nil || provider != nil {
		t.Fatalf("code read must be exact: %+v, %v", provider, err)
	}
	invalid := profile
	invalid.GroupID = -1
	for name, write := range map[string]func() error{
		"create": func() error { _, err := repo.Create(ctx, "ORPHAN", invalid); return err },
		"update": func() error { _, err := repo.Update(ctx, created.ID, invalid); return err },
		"patch": func() error {
			_, err := repo.Patch(ctx, created.ID, domain.Changes{GroupID: nullable.NewNullableWithValue(int64(-1))})
			return err
		},
	} {
		counter.Count.Store(0)
		err := write()
		if !errors.Is(err, domain.ErrGroupNotFound) || !errors.As(err, &native) || native.Code != "23503" ||
			errors.Is(err, domain.ErrCodeConflict) {
			t.Fatalf("%s lost parent error: %v", name, err)
		}
		assertQueries(t, pool, counter, 1)
	}
	unchanged, err := repo.GetByID(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(unchanged, &created) {
		t.Fatalf("failed transfers changed provider: %+v, %v", unchanged, err)
	}
	_, err = repo.Create(ctx, strings.Repeat("X", 56), profile)
	if !errors.As(err, &native) || native.Code != "22001" || errors.Is(err, domain.ErrCodeConflict) {
		t.Fatalf("unrelated storage error reclassified: %v", err)
	}
}

func TestProviderCallerTransaction(t *testing.T) {
	ctx, pool, repo, _, groupID := providerFixture(t)
	profile := domain.Profile{GroupID: groupID, Title: "Provider"}
	abort := errors.New("abort changes")
	for code, rollback := range map[string]bool{"ROLLBACK": true, "COMMIT": false} {
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			owned := providerstore.Repository{DB: tx}
			created, err := owned.Create(ctx, code, profile)
			if err != nil {
				return err
			}
			page, err := owned.List(ctx, domain.Filter{GroupID: &groupID, Limit: 10})
			if err != nil {
				return err
			}
			if page.Total == 0 || len(page.Items) == 0 {
				t.Error("transaction cannot read its own insert")
			}
			if _, err := owned.Patch(ctx, created.ID, domain.Changes{Title: nullable.NewNullableWithValue("Changed")}); err != nil {
				return err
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
		t.Fatal("transaction retained a pooled connection")
	}
}
