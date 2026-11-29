//go:build integration

package postgres_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/domain"
	assetpg "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/infra/postgres"
)

func TestSingleAssetCRUD(t *testing.T) {
	ctx, pool, repo, counter := repositoryFixture(t)
	color, icon := "#FFD700", "https://example.test/gold.svg"
	profile := domain.Profile{Title: "طلای ۱۸ عیار", IsActive: true, Color: &color, IconURL: &icon, Priority: 3}
	created, err := repo.Create(ctx, "GOLD_18", profile)
	if err != nil {
		t.Fatal(err)
	}
	if created.ID <= 0 || created.Code != "GOLD_18" || created.Title != profile.Title || !created.IsActive ||
		created.Color == nil || *created.Color != color || created.IconURL == nil || *created.IconURL != icon ||
		created.Priority != 3 || created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
		t.Fatalf("create lost asset fields: %+v", created)
	}
	assertQueryCount(t, pool, counter, 1)
	counter.Count.Store(0)
	byID, err := repo.GetByID(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(byID, &created) {
		t.Fatalf("ID read: %+v, %v", byID, err)
	}
	assertQueryCount(t, pool, counter, 1)
	counter.Count.Store(0)
	byCode, err := repo.GetByCode(ctx, created.Code)
	if err != nil || !reflect.DeepEqual(byCode, &created) {
		t.Fatalf("code read: %+v, %v", byCode, err)
	}
	assertQueryCount(t, pool, counter, 1)
	counter.Count.Store(0)
	updated, err := repo.Update(ctx, created.ID, domain.Profile{Title: "Updated gold"})
	if err != nil {
		t.Fatal(err)
	}
	if updated == nil || updated.Title != "Updated gold" || updated.IsActive || updated.Priority != 0 ||
		updated.Color != nil || updated.IconURL != nil || updated.Code != created.Code ||
		!updated.CreatedAt.Equal(created.CreatedAt) || !updated.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("update lost zero/null values or changed identity: %+v", updated)
	}
	assertQueryCount(t, pool, counter, 1)
	counter.Count.Store(0)
	deleted, err := repo.Delete(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(deleted, updated) {
		t.Fatalf("delete must return the removed record: %+v, %v", deleted, err)
	}
	assertQueryCount(t, pool, counter, 1)
	if missing, err := repo.GetByID(ctx, created.ID); err != nil || missing != nil {
		t.Fatalf("deleted asset remains: %+v, %v", missing, err)
	}
}

func TestMissingAssetsAndDuplicateCode(t *testing.T) {
	ctx, _, repo, _ := repositoryFixture(t)
	for name, read := range map[string]func() (*domain.Asset, error){
		"ID":     func() (*domain.Asset, error) { return repo.GetByID(ctx, 0) },
		"code":   func() (*domain.Asset, error) { return repo.GetByCode(ctx, "missing") },
		"update": func() (*domain.Asset, error) { return repo.Update(ctx, 0, domain.Profile{Title: "Missing"}) },
		"delete": func() (*domain.Asset, error) { return repo.Delete(ctx, 0) },
	} {
		if asset, err := read(); asset != nil || err != nil {
			t.Fatalf("missing %s: %+v, %v", name, asset, err)
		}
	}
	if _, err := repo.Create(ctx, "GOLD", domain.Profile{Title: "Gold", IsActive: true}); err != nil {
		t.Fatal(err)
	}
	_, err := repo.Create(ctx, "GOLD", domain.Profile{Title: "Duplicate", IsActive: true})
	var conflict *pgconn.PgError
	if !errors.As(err, &conflict) || conflict.Code != "23505" {
		t.Fatalf("duplicate code must preserve the native conflict: %v", err)
	}
	if _, err := repo.Create(ctx, "gold", domain.Profile{Title: "Exact case"}); err != nil {
		t.Fatalf("case-distinct code must remain independent: %v", err)
	}
	if wrongCase, err := repo.GetByCode(ctx, "Gold"); err != nil || wrongCase != nil {
		t.Fatalf("single code read must be case-sensitive: %+v, %v", wrongCase, err)
	}
}

func TestRepositoryJoinsCallerCommitAndRollback(t *testing.T) {
	ctx, pool, repo, _ := repositoryFixture(t)
	rollback := errors.New("abort asset changes")
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		writer := assetpg.Repository{DB: tx}
		if _, err := writer.Create(ctx, "ROLLBACK", domain.Profile{Title: "Rollback"}); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	if asset, err := repo.GetByCode(ctx, "ROLLBACK"); err != nil || asset != nil {
		t.Fatalf("repository committed the caller's rolled-back change: %+v, %v", asset, err)
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := (assetpg.Repository{DB: tx}).Create(ctx, "COMMIT", domain.Profile{Title: "Committed"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if asset, err := repo.GetByCode(ctx, "COMMIT"); err != nil || asset == nil {
		t.Fatalf("caller commit was not retained: %+v, %v", asset, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("transaction retained a pooled connection")
	}
}
