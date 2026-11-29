//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/domain"
	bubblepg "github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/infra/postgres"
)

func TestSingleBubbleCRUDIsIndependentOfAssets(t *testing.T) {
	ctx, pool, repo, counter := repositoryFixture(t)
	color, icon := "#FFD700", "/bubble.svg"
	profile := domain.Profile{Title: "حباب طلا", IsActive: true, Color: &color, IconURL: &icon, Priority: 4}
	created, err := repo.Create(ctx, "GOLD", profile)
	if err != nil {
		t.Fatal(err)
	}
	if created.ID <= 0 || created.Title != profile.Title || created.Code != "GOLD" || !created.IsActive ||
		created.Color == nil || *created.Color != color || created.IconURL == nil || *created.IconURL != icon ||
		created.Priority != 4 || created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
		t.Fatalf("create lost bubble fields: %+v", created)
	}
	assertQueryCount(t, pool, counter, 1)
	for _, read := range []func() (*domain.Bubble, error){
		func() (*domain.Bubble, error) { return repo.GetByID(ctx, created.ID) },
		func() (*domain.Bubble, error) { return repo.GetByCode(ctx, created.Code) },
	} {
		counter.Count.Store(0)
		found, err := read()
		if err != nil || !reflect.DeepEqual(found, &created) {
			t.Fatalf("read changed the stored bubble: %+v, %v", found, err)
		}
		assertQueryCount(t, pool, counter, 1)
	}
	counter.Count.Store(0)
	updated, err := repo.Update(ctx, created.ID, domain.Profile{Title: "Updated bubble"})
	if err != nil || updated == nil {
		t.Fatalf("update: %+v, %v", updated, err)
	}
	if updated.Title != "Updated bubble" || updated.IsActive || updated.Color != nil || updated.IconURL != nil ||
		updated.Priority != 0 || updated.Code != created.Code || !updated.CreatedAt.Equal(created.CreatedAt) ||
		!updated.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("update lost zero/null values or changed identity: %+v", updated)
	}
	assertQueryCount(t, pool, counter, 1)
	if _, err := pool.Exec(ctx, "INSERT INTO assets (title, code) VALUES ($1, $2)", "Independent asset", created.Code); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	deleted, err := repo.Delete(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(deleted, updated) {
		t.Fatalf("delete must return the removed definition: %+v, %v", deleted, err)
	}
	assertQueryCount(t, pool, counter, 1)
	if found, err := repo.GetByID(ctx, created.ID); err != nil || found != nil {
		t.Fatalf("deleted bubble remains: %+v, %v", found, err)
	}
	var title string
	if err := pool.QueryRow(ctx, "SELECT title FROM assets WHERE code = $1", created.Code).Scan(&title); err != nil || title != "Independent asset" {
		t.Fatalf("bubble deletion changed its matching asset: %q, %v", title, err)
	}
}

func TestMissingBubblesAndExactCodeConflicts(t *testing.T) {
	ctx, pool, repo, counter := repositoryFixture(t)
	for name, operation := range map[string]func() (*domain.Bubble, error){
		"ID":     func() (*domain.Bubble, error) { return repo.GetByID(ctx, 0) },
		"code":   func() (*domain.Bubble, error) { return repo.GetByCode(ctx, "missing") },
		"update": func() (*domain.Bubble, error) { return repo.Update(ctx, 0, domain.Profile{Title: "Missing"}) },
		"delete": func() (*domain.Bubble, error) { return repo.Delete(ctx, 0) },
	} {
		counter.Count.Store(0)
		if bubble, err := operation(); err != nil || bubble != nil {
			t.Fatalf("missing %s: %+v, %v", name, bubble, err)
		}
		assertQueryCount(t, pool, counter, 1)
	}
	if _, err := repo.Create(ctx, "GOLD", domain.Profile{Title: "Upper"}); err != nil {
		t.Fatal(err)
	}
	_, err := repo.Create(ctx, "GOLD", domain.Profile{Title: "Duplicate"})
	var conflict *pgconn.PgError
	if !errors.As(err, &conflict) || conflict.Code != "23505" || conflict.ConstraintName != "bubbles_code_key" {
		t.Fatalf("duplicate code lost its native conflict: %v", err)
	}
	if _, err := repo.Create(ctx, "gold", domain.Profile{Title: "Lower"}); err != nil {
		t.Fatalf("case-distinct codes must remain independent: %v", err)
	}
	if bubble, err := repo.GetByCode(ctx, "Gold"); err != nil || bubble != nil {
		t.Fatalf("code lookup must match exactly: %+v, %v", bubble, err)
	}
}

func TestBubbleRepositoryRespectsCallerTransactions(t *testing.T) {
	ctx, pool, repo, _ := repositoryFixture(t)
	abort := errors.New("abort bubble changes")
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := (bubblepg.Repository{DB: tx}).Create(ctx, "ROLLBACK", domain.Profile{Title: "Rollback"})
		if err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatal(err)
	}
	if bubble, err := repo.GetByCode(ctx, "ROLLBACK"); err != nil || bubble != nil {
		t.Fatalf("repository committed a rolled-back insertion: %+v, %v", bubble, err)
	}
	var committed domain.Bubble
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var err error
		committed, err = (bubblepg.Repository{DB: tx}).Create(ctx, "COMMIT", domain.Profile{Title: "Committed", IsActive: true})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		writer := bubblepg.Repository{DB: tx}
		if _, err := writer.Update(ctx, committed.ID, domain.Profile{Title: "Uncommitted"}); err != nil {
			return err
		}
		if _, err := writer.Delete(ctx, committed.ID); err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatal(err)
	}
	if bubble, err := repo.GetByCode(ctx, committed.Code); err != nil || !reflect.DeepEqual(bubble, &committed) {
		t.Fatalf("caller rollback did not restore the committed bubble: %+v, %v", bubble, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("transaction retained a pooled connection")
	}
}

func TestCanceledBubbleOperationsPreserveData(t *testing.T) {
	ctx, pool, repo, _ := repositoryFixture(t)
	created, err := repo.Create(ctx, "UNCHANGED", domain.Profile{Title: "Original"})
	if err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for name, operation := range map[string]func() error{
		"create": func() error {
			_, err := repo.Create(canceled, "CANCELED", domain.Profile{Title: "Canceled"})
			return err
		},
		"ID":   func() error { _, err := repo.GetByID(canceled, created.ID); return err },
		"code": func() error { _, err := repo.GetByCode(canceled, created.Code); return err },
		"update": func() error {
			_, err := repo.Update(canceled, created.ID, domain.Profile{Title: "Canceled"})
			return err
		},
		"delete": func() error { _, err := repo.Delete(canceled, created.ID); return err },
	} {
		if err := operation(); !errors.Is(err, context.Canceled) {
			t.Fatalf("%s lost cancellation: %v", name, err)
		}
	}
	page, err := repo.List(ctx, domain.Filter{Limit: 10})
	if err != nil || len(page.Items) != 1 || !reflect.DeepEqual(page.Items[0], created) || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("canceled operation changed data or retained a connection: %+v, %v", page, err)
	}
}
