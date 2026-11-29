//go:build integration

package services_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/oapi-codegen/nullable"

	symbolservice "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	symbolpg "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestSymbolServiceLifecycleAndPatch(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	var assetID int64
	if err := pool.QueryRow(ctx, "INSERT INTO assets (title, code) VALUES ('Gold', 'GOLD') RETURNING id").Scan(&assetID); err != nil {
		t.Fatal(err)
	}
	service := symbolservice.Single{Repository: symbolpg.Repository{DB: pool}}
	description, color, icon := "Domestic gram", "#FFD700", "/icons/gold.svg"
	input := domain.CreateInput{AssetID: assetID, Code: "GOLD_GRAM", Title: "Gold gram", Currency: domain.CurrencyRial,
		Description: &description, Color: &color, IconURL: &icon, Priority: nullable.NewNullableWithValue(int32(7))}
	counter.Count.Store(0)
	created, err := service.Create(ctx, input)
	if err != nil || !created.IsActive || created.Priority != 7 || created.AssetID != assetID || created.Currency != domain.CurrencyRial {
		t.Fatalf("create defaults or identity: %+v, %v", created, err)
	}
	if counter.Count.Load() != 1 {
		t.Fatal("symbol creation must not perform a separate asset lookup")
	}
	counter.Count.Store(0)
	updated, err := service.Update(ctx, created.ID, domain.Changes{Title: nullable.NewNullableWithValue("Updated")})
	if err != nil || updated.Title != "Updated" || !updated.IsActive || updated.Priority != 7 ||
		updated.Currency != created.Currency || updated.AssetID != assetID || updated.Code != created.Code ||
		updated.Description == nil || *updated.Description != description || updated.Color == nil || *updated.Color != color ||
		updated.IconURL == nil || *updated.IconURL != icon || !updated.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("partial update changed omitted fields or identity: %+v, %v", updated, err)
	}
	if counter.Count.Load() != 1 || pool.Stat().AcquiredConns() != 0 {
		t.Fatal("patch must use one statement and release its connection")
	}
	updated, err = service.Update(ctx, created.ID, domain.Changes{
		Currency: nullable.NewNullableWithValue(domain.CurrencyUSD), IsActive: nullable.NewNullableWithValue(false),
		Priority: nullable.NewNullableWithValue(int32(0)), Description: nullable.NewNullNullable[string](),
		Color: nullable.NewNullNullable[string](), IconURL: nullable.NewNullNullable[string](),
	})
	if err != nil || updated.Currency != domain.CurrencyUSD || updated.IsActive || updated.Priority != 0 ||
		updated.Description != nil || updated.Color != nil || updated.IconURL != nil || updated.Title != "Updated" {
		t.Fatalf("explicit values/clearing lost: %+v, %v", updated, err)
	}
	updated, err = service.Update(ctx, created.ID, domain.Changes{Description: nullable.NewNullableWithValue("")})
	if err != nil || updated.Description == nil || *updated.Description != "" {
		t.Fatalf("description-only patch lost explicit empty text: %+v, %v", updated, err)
	}
	counter.Count.Store(0)
	if _, err := service.Update(ctx, created.ID, domain.Changes{}); !errors.Is(err, domain.ErrInvalidInput) || counter.Count.Load() != 0 {
		t.Fatalf("empty patch reached storage: %v", err)
	}
	byID, err := service.GetByID(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(byID, updated) {
		t.Fatalf("inactive ID read: %+v, %v", byID, err)
	}
	byCode, err := service.GetByCode(ctx, created.Code)
	if err != nil || !reflect.DeepEqual(byCode, updated) {
		t.Fatalf("exact code read: %+v, %v", byCode, err)
	}
	if _, err := service.GetByCode(ctx, "gold_gram"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("case-sensitive missing code: %v", err)
	}
	_, err = service.Create(ctx, input)
	var conflict *pgconn.PgError
	if !errors.Is(err, domain.ErrCodeConflict) || !errors.As(err, &conflict) || conflict.Code != "23505" {
		t.Fatalf("code conflict lost identity or native cause: %v", err)
	}
	input.AssetID, input.Code = assetID+1000, "ORPHAN"
	counter.Count.Store(0)
	_, err = service.Create(ctx, input)
	var missingAsset *pgconn.PgError
	if !errors.Is(err, domain.ErrAssetNotFound) || !errors.As(err, &missingAsset) || missingAsset.Code != "23503" || counter.Count.Load() != 1 {
		t.Fatalf("missing asset must preserve its native cause with no preread: queries=%d error=%v", counter.Count.Load(), err)
	}
	input.AssetID, input.Code = assetID, "EXPLICIT_FALSE"
	input.IsActive, input.Priority = nullable.NewNullableWithValue(false), nullable.NewNullableWithValue(int32(0))
	explicit, err := service.Create(ctx, input)
	if err != nil || explicit.IsActive || explicit.Priority != 0 {
		t.Fatalf("creation overwrote explicit false/zero: %+v, %v", explicit, err)
	}
	input.Code, input.Priority = "DEFAULT_PRIORITY", nil
	defaults, err := service.Create(ctx, input)
	if err != nil || defaults.Priority != 0 {
		t.Fatalf("omitted priority must default to zero: %+v, %v", defaults, err)
	}
	deleted, err := service.Delete(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(deleted, updated) {
		t.Fatalf("deleted symbol output: %+v, %v", deleted, err)
	}
	if _, err := service.GetByID(ctx, created.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing symbol read: %v", err)
	}
	if _, err := service.Update(ctx, created.ID, domain.Changes{Title: nullable.NewNullableWithValue("Missing")}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing symbol patch: %v", err)
	}
	if _, err := service.Delete(ctx, created.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing symbol delete: %v", err)
	}
}

func TestSymbolServicePreservesTransactionCancellationAndCascade(t *testing.T) {
	ctx, pool, _ := testutil.Postgres(t)
	var assetID int64
	if err := pool.QueryRow(ctx, "INSERT INTO assets (title, code) VALUES ('Gold', 'GOLD') RETURNING id").Scan(&assetID); err != nil {
		t.Fatal(err)
	}
	input := domain.CreateInput{AssetID: assetID, Code: "ROLLBACK", Title: "Gold", Currency: domain.CurrencyRial}
	abort := errors.New("abort symbol changes")
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		service := symbolservice.Single{Repository: symbolpg.Repository{DB: tx}}
		created, err := service.Create(ctx, input)
		if err != nil {
			return err
		}
		if _, err := service.Update(ctx, created.ID, domain.Changes{Title: nullable.NewNullableWithValue("Changed")}); err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatal(err)
	}
	service := symbolservice.Single{Repository: symbolpg.Repository{DB: pool}}
	if _, err := service.GetByCode(ctx, input.Code); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("service committed a caller-owned transaction: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	input.Code = "CANCELED"
	if _, err := service.Create(canceled, input); !errors.Is(err, context.Canceled) {
		t.Fatalf("creation lost cancellation: %v", err)
	}
	if _, err := service.GetByCode(ctx, input.Code); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("canceled creation persisted: %v", err)
	}
	input.Code = "CASCADE"
	created, err := service.Create(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM assets WHERE id = $1", assetID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.GetByID(ctx, created.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("asset deletion left its symbol: %v", err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("service retained a pooled connection")
	}
}
