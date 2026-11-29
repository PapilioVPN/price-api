//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
)

func TestProviderCredentialReplacementAndClearing(t *testing.T) {
	ctx, pool, repo, counter, groupID := providerFixture(t)
	profile := domain.Profile{GroupID: groupID, Title: "Provider", IsActive: true}
	provider, err := repo.Create(ctx, "SOURCE", profile)
	if err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	got, err := repo.GetCredentials(ctx, provider.ID)
	if err != nil || got == nil || got.ProviderID != provider.ID || got.Values != nil {
		t.Fatalf("new provider credentials: %v", err)
	}
	assertQueries(t, pool, counter, 1)
	for _, values := range []map[string]string{
		{"Authorization": "Bearer test-token", "SessionId": "9007199254740993", "username": "کاربر/a?b"},
		{"token": "replacement"}, {}, nil,
	} {
		counter.Count.Store(0)
		saved, err := repo.SetCredentials(ctx, provider.ID, values)
		if err != nil || saved == nil || saved.ProviderID != provider.ID || !reflect.DeepEqual(saved.Values, values) {
			t.Fatalf("replace credentials: %v", err)
		}
		assertQueries(t, pool, counter, 1)
		counter.Count.Store(0)
		stored, err := repo.GetCredentials(ctx, provider.ID)
		if err != nil || !reflect.DeepEqual(stored, saved) {
			t.Fatalf("read credentials: %v", err)
		}
		assertQueries(t, pool, counter, 1)
	}
	current, err := repo.GetByID(ctx, provider.ID)
	if err != nil || current == nil || !current.UpdatedAt.After(provider.UpdatedAt) {
		t.Fatalf("credential write timestamp: %v", err)
	}
	provider.UpdatedAt = current.UpdatedAt
	if !reflect.DeepEqual(*current, provider) {
		t.Fatal("credential write changed provider profile")
	}
	values := map[string]string{"token": "preserve"}
	if _, err := repo.SetCredentials(ctx, provider.ID, values); err != nil {
		t.Fatal(err)
	}
	profile.Title = "Updated profile"
	if _, err := repo.Update(ctx, provider.ID, profile); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.GetCredentials(ctx, provider.ID); err != nil || got == nil || !reflect.DeepEqual(got.Values, values) {
		t.Fatalf("profile update changed credentials: %v", err)
	}
	for _, operation := range []func() (*domain.Credentials, error){
		func() (*domain.Credentials, error) { return repo.GetCredentials(ctx, -1) },
		func() (*domain.Credentials, error) { return repo.SetCredentials(ctx, -1, values) },
	} {
		counter.Count.Store(0)
		if got, err := operation(); err != nil || got != nil {
			t.Fatalf("missing provider credentials: %v", err)
		}
		assertQueries(t, pool, counter, 1)
	}
}

func TestProviderCredentialSetReadsAndFailures(t *testing.T) {
	ctx, pool, repo, counter, groupID := providerFixture(t)
	rows, err := pool.Query(ctx, `INSERT INTO providers (group_id, title, code, is_active, credentials)
		SELECT $1, 'Provider ' || n, 'CREDENTIALS_' || n, FALSE,
			CASE WHEN n % 2 = 0 THEN jsonb_build_object('token', 'token-' || n) END
		FROM generate_series(1, 100) n RETURNING id`, groupID)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 10, 100} {
		counter.Count.Store(0)
		set := append(append([]int64{}, ids[:size]...), ids[0], -1)
		got, err := repo.GetCredentialsByProviderIDs(ctx, set)
		if err != nil || len(got) != size {
			t.Fatalf("credential set size %d: count=%d error=%v", size, len(got), err)
		}
		seen := make(map[int64]bool)
		for _, credentials := range got {
			if seen[credentials.ProviderID] {
				t.Fatal("duplicate credentials")
			}
			seen[credentials.ProviderID] = true
		}
		for _, id := range ids[:size] {
			if !seen[id] {
				t.Fatal("missing requested provider")
			}
		}
		assertQueries(t, pool, counter, 1)
	}
	counter.Count.Store(0)
	if got, err := repo.GetCredentialsByProviderIDs(ctx, nil); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty set: %v", err)
	}
	assertQueries(t, pool, counter, 0)
	counter.Count.Store(0)
	if got, err := repo.GetCredentialsByProviderIDs(ctx, []int64{-1}); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("absent set: %v", err)
	}
	assertQueries(t, pool, counter, 1)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, operation := range []func() error{
		func() error { _, err := repo.GetCredentials(canceled, ids[0]); return err },
		func() error { _, err := repo.SetCredentials(canceled, ids[0], nil); return err },
		func() error { _, err := repo.GetCredentialsByProviderIDs(canceled, ids); return err },
	} {
		if err := operation(); !errors.Is(err, context.Canceled) {
			t.Fatalf("credential cancellation lost: %v", err)
		}
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE providers RENAME COLUMN credentials TO unavailable_credentials"); err != nil {
		t.Fatal(err)
	}
	for _, operation := range []func() error{
		func() error { _, err := repo.GetCredentials(ctx, ids[0]); return err },
		func() error { _, err := repo.SetCredentials(ctx, ids[0], nil); return err },
		func() error { _, err := repo.GetCredentialsByProviderIDs(ctx, ids); return err },
	} {
		var native *pgconn.PgError
		if err := operation(); !errors.As(err, &native) || native.Code != "42703" {
			t.Fatalf("credential native error lost: %v", err)
		}
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("credential operation retained a connection")
	}
}
