//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/sources/groups/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/groups/domain"
	groupstore "github.com/PapilioVPN/price-api/internal/modules/sources/groups/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestGroupRepositoryUsesCallerTransaction(t *testing.T) {
	ctx, pool, _ := testutil.Postgres(t)
	for _, commit := range []bool{false, true} {
		t.Run(map[bool]string{false: "rollback", true: "commit"}[commit], func(t *testing.T) {
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			repo := groupstore.Repository{DB: tx}
			created, err := repo.Create(ctx, "Mixed-Code", domain.Profile{Title: "Original", IsActive: true})
			if err != nil {
				t.Fatal(err)
			}
			updated, err := repo.Update(ctx, created.ID, domain.Profile{Title: "Replacement", IsActive: false})
			if err != nil || updated == nil || updated.Title != "Replacement" || updated.IsActive ||
				updated.Code != created.Code || !updated.CreatedAt.Equal(created.CreatedAt) {
				t.Fatalf("full profile update lost identity or false: %+v, %v", updated, err)
			}
			patched, err := repo.Patch(ctx, created.ID, domain.Changes{Title: nullable.NewNullableWithValue("Patched")})
			if err != nil || patched == nil || patched.Title != "Patched" || patched.IsActive {
				t.Fatalf("patch lost omitted activity: %+v, %v", patched, err)
			}
			if commit {
				err = tx.Commit(ctx)
			} else {
				err = tx.Rollback(ctx)
			}
			if err != nil {
				t.Fatal(err)
			}
			stored, err := (groupstore.Repository{DB: pool}).GetByCode(ctx, created.Code)
			if err != nil || (stored != nil) != commit {
				t.Fatalf("caller transaction outcome lost: group=%+v commit=%v error=%v", stored, commit, err)
			}
			if pool.Stat().AcquiredConns() != 0 {
				t.Fatal("repository retained a pooled connection")
			}
		})
	}
}

func TestGroupRepositoryErrorsAndEmptySets(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	repo := groupstore.Repository{DB: pool}
	collection := services.Collection{Repository: repo}
	for _, read := range []func() ([]domain.Group, error){
		func() ([]domain.Group, error) { return collection.GetByIDs(ctx, nil) },
		func() ([]domain.Group, error) { return collection.GetByCodes(ctx, []string{}) },
	} {
		items, err := read()
		if err != nil || items == nil || len(items) != 0 || counter.Count.Load() != 0 {
			t.Fatalf("empty set performed I/O or lost empty collection: %+v, %v queries=%d", items, err, counter.Count.Load())
		}
	}
	created, err := repo.Create(ctx, "G", domain.Profile{Title: "Group", IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.Create(ctx, "G", domain.Profile{Title: "Duplicate"})
	var conflict *pgconn.PgError
	if !errors.Is(err, domain.ErrCodeConflict) || !errors.As(err, &conflict) || conflict.ConstraintName != "source_groups_code_key" {
		t.Fatalf("duplicate lost application classification or native cause: %v", err)
	}
	for _, read := range []func() (*domain.Group, error){
		func() (*domain.Group, error) { return repo.GetByID(ctx, -1) },
		func() (*domain.Group, error) { return repo.GetByCode(ctx, "missing") },
		func() (*domain.Group, error) { return repo.Update(ctx, -1, domain.Profile{Title: "Missing"}) },
		func() (*domain.Group, error) { return repo.Delete(ctx, -1) },
	} {
		if group, err := read(); err != nil || group != nil {
			t.Fatalf("missing single must return nil: %+v, %v", group, err)
		}
	}
	// Native failures remain inspectable and do not gain an unrelated classification.
	_, err = repo.Create(ctx, "LONG", domain.Profile{Title: strings.Repeat("x", 56)})
	var native *pgconn.PgError
	if !errors.As(err, &native) || errors.Is(err, domain.ErrCodeConflict) {
		t.Fatalf("native storage error lost or misclassified: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, operation := range []func() error{
		func() error { _, err := repo.Create(canceled, "CANCELED", domain.Profile{Title: "Group"}); return err },
		func() error { _, err := repo.GetByID(canceled, created.ID); return err },
		func() error {
			_, err := repo.Update(canceled, created.ID, domain.Profile{Title: "Changed"})
			return err
		},
		func() error {
			_, err := repo.Patch(canceled, created.ID, domain.Changes{IsActive: nullable.NewNullableWithValue(false)})
			return err
		},
		func() error { _, err := repo.Delete(canceled, created.ID); return err },
		func() error { _, err := repo.GetByIDs(canceled, []int64{created.ID}); return err },
		func() error { _, err := repo.GetByCodes(canceled, []string{created.Code}); return err },
		func() error { _, err := repo.List(canceled, domain.Filter{Limit: 1}); return err },
	} {
		if err := operation(); !errors.Is(err, context.Canceled) {
			t.Fatalf("native operation lost cancellation: %v", err)
		}
	}
	stored, err := repo.GetByID(ctx, created.ID)
	if err != nil || stored == nil || stored.Title != created.Title || !stored.IsActive || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("canceled operations changed data or retained a connection: %+v, %v", stored, err)
	}
}

func TestGroupDeletionPreservesNativeReferenceError(t *testing.T) {
	ctx, pool, _ := testutil.Postgres(t)
	repo := groupstore.Repository{DB: pool}
	group, err := repo.Create(ctx, "USED", domain.Profile{Title: "Used group", IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO providers (group_id, title, code) VALUES ($1, $2, $3)", group.ID, "Provider", "P"); err != nil {
		t.Fatal(err)
	}
	deleted, err := repo.Delete(ctx, group.ID)
	var native *pgconn.PgError
	if deleted != nil || !errors.Is(err, domain.ErrInUse) || !errors.As(err, &native) || native.Code != "23001" {
		t.Fatalf("native reference error lost or misclassified: deleted=%+v error=%v", deleted, err)
	}
	stored, err := repo.GetByID(ctx, group.ID)
	if err != nil || stored == nil || stored.Code != group.Code || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("failed deletion changed the group or retained a connection: %+v, %v", stored, err)
	}
}
