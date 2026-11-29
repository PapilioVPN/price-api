//go:build integration

package postgres_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	symbolpg "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/infra/postgres"
)

func TestSingleSymbolCRUD(t *testing.T) {
	ctx, pool, repo, counter, assetID := repositoryFixture(t)
	description, color, icon := "Domestic gram", "#FFD700", "https://example.test/gold.svg"
	profile := domain.Profile{Title: "گرم طلا", Currency: domain.CurrencyRial, IsActive: true,
		Description: &description, Color: &color, IconURL: &icon, Priority: 3}
	created, err := repo.Create(ctx, assetID, "GOLD_GRAM", profile)
	if err != nil {
		t.Fatal(err)
	}
	if created.ID <= 0 || created.AssetID != assetID || created.Code != "GOLD_GRAM" ||
		created.Title != profile.Title || created.Currency != domain.CurrencyRial || !created.IsActive ||
		created.Description == nil || *created.Description != description || created.Color == nil || *created.Color != color ||
		created.IconURL == nil || *created.IconURL != icon || created.Priority != 3 ||
		created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
		t.Fatalf("create lost symbol fields: %+v", created)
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
	updated, err := repo.Update(ctx, created.ID, domain.Profile{Title: "Updated", Currency: domain.CurrencyUSD})
	if err != nil || updated == nil {
		t.Fatalf("update: %+v, %v", updated, err)
	}
	if updated.Title != "Updated" || updated.Currency != domain.CurrencyUSD || updated.IsActive ||
		updated.Priority != 0 || updated.Description != nil || updated.Color != nil || updated.IconURL != nil ||
		updated.Code != created.Code || updated.AssetID != assetID || !updated.CreatedAt.Equal(created.CreatedAt) ||
		!updated.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("update lost zero/null values or changed identity: %+v", updated)
	}
	assertQueryCount(t, pool, counter, 1)
	counter.Count.Store(0)
	deleted, err := repo.Delete(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(deleted, updated) {
		t.Fatalf("delete must return removed symbol: %+v, %v", deleted, err)
	}
	assertQueryCount(t, pool, counter, 1)
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM assets WHERE id = $1", assetID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("symbol deletion affected its asset: count=%d error=%v", count, err)
	}
}

func TestSymbolPatchPreservesPresenceAndIdentity(t *testing.T) {
	ctx, pool, repo, counter, assetID := repositoryFixture(t)
	description, color, icon := "Description", "#FFD700", "https://example.test/icon.svg"
	created, err := repo.Create(ctx, assetID, "GOLD", domain.Profile{Title: "Gold", Currency: domain.CurrencyRial,
		IsActive: true, Description: &description, Color: &color, IconURL: &icon, Priority: 9})
	if err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	patched, err := repo.Patch(ctx, created.ID, domain.Changes{
		Currency: nullable.NewNullableWithValue(domain.CurrencyUSD), IsActive: nullable.NewNullableWithValue(false),
		Priority: nullable.NewNullableWithValue(int32(0)), Description: nullable.NewNullNullable[string](),
		Color: nullable.NewNullNullable[string](), IconURL: nullable.NewNullNullable[string](),
	})
	if err != nil || patched == nil {
		t.Fatalf("patch: %+v, %v", patched, err)
	}
	if patched.Title != created.Title || patched.Code != created.Code || patched.AssetID != assetID ||
		patched.Currency != domain.CurrencyUSD || patched.IsActive || patched.Priority != 0 ||
		patched.Description != nil || patched.Color != nil || patched.IconURL != nil ||
		!patched.CreatedAt.Equal(created.CreatedAt) || !patched.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("patch lost absence/null/zero semantics or changed identity: %+v", patched)
	}
	assertQueryCount(t, pool, counter, 1)
	counter.Count.Store(0)
	patched, err = repo.Patch(ctx, created.ID, domain.Changes{
		Title: nullable.NewNullableWithValue("Renamed"), Description: nullable.NewNullableWithValue(""),
	})
	if err != nil || patched == nil || patched.Title != "Renamed" || patched.Description == nil || *patched.Description != "" ||
		patched.Currency != domain.CurrencyUSD || patched.IsActive || patched.Priority != 0 {
		t.Fatalf("patch must preserve omitted values and explicit empty description: %+v, %v", patched, err)
	}
	assertQueryCount(t, pool, counter, 1)
}

func TestMissingSymbolsAndStorageErrors(t *testing.T) {
	ctx, pool, repo, counter, assetID := repositoryFixture(t)
	for name, read := range map[string]func() (*domain.Symbol, error){
		"ID":   func() (*domain.Symbol, error) { return repo.GetByID(ctx, 0) },
		"code": func() (*domain.Symbol, error) { return repo.GetByCode(ctx, "missing") },
		"update": func() (*domain.Symbol, error) {
			return repo.Update(ctx, 0, domain.Profile{Title: "Missing", Currency: domain.CurrencyRial})
		},
		"patch": func() (*domain.Symbol, error) {
			return repo.Patch(ctx, 0, domain.Changes{Title: nullable.NewNullableWithValue("Missing")})
		},
		"delete": func() (*domain.Symbol, error) { return repo.Delete(ctx, 0) },
	} {
		counter.Count.Store(0)
		if symbol, err := read(); err != nil || symbol != nil {
			t.Fatalf("missing %s: %+v, %v", name, symbol, err)
		}
		assertQueryCount(t, pool, counter, 1)
	}
	profile := domain.Profile{Title: "Gold", Currency: domain.CurrencyRial}
	if _, err := repo.Create(ctx, assetID, "GOLD", profile); err != nil {
		t.Fatal(err)
	}
	_, err := repo.Create(ctx, assetID, "GOLD", profile)
	var conflict *pgconn.PgError
	if !errors.Is(err, domain.ErrCodeConflict) || !errors.As(err, &conflict) || conflict.Code != "23505" {
		t.Fatalf("code conflict lost sentinel or native cause: %v", err)
	}
	if _, err := repo.Create(ctx, assetID, "gold", profile); err != nil {
		t.Fatalf("case-distinct code must be independent: %v", err)
	}
	if symbol, err := repo.GetByCode(ctx, "Gold"); err != nil || symbol != nil {
		t.Fatalf("code read must be case-sensitive: %+v, %v", symbol, err)
	}
	_, err = repo.Create(ctx, -1, "ORPHAN", profile)
	var missingAsset *pgconn.PgError
	if !errors.As(err, &missingAsset) || missingAsset.Code != "23503" || errors.Is(err, domain.ErrCodeConflict) {
		t.Fatalf("foreign key error was lost or classified as a code conflict: %v", err)
	}
}

func TestSymbolRepositoryJoinsCallerTransaction(t *testing.T) {
	ctx, pool, repo, _, assetID := repositoryFixture(t)
	profile := domain.Profile{Title: "Gold", Currency: domain.CurrencyRial}
	abort := errors.New("abort symbol changes")
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := (symbolpg.Repository{DB: tx}).Create(ctx, assetID, "ROLLBACK", profile); err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatal(err)
	}
	if symbol, err := repo.GetByCode(ctx, "ROLLBACK"); err != nil || symbol != nil {
		t.Fatalf("repository committed a rolled-back write: %+v, %v", symbol, err)
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := (symbolpg.Repository{DB: tx}).Create(ctx, assetID, "COMMIT", profile)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if symbol, err := repo.GetByCode(ctx, "COMMIT"); err != nil || symbol == nil {
		t.Fatalf("caller commit was not retained: %+v, %v", symbol, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("transaction retained a pooled connection")
	}
}
