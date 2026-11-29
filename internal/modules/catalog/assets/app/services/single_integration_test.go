//go:build integration

package services_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/oapi-codegen/nullable"

	assetservice "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/domain"
	assetpg "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestServiceAssetLifecycleAndPatch(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	service := assetservice.Single{Repository: assetpg.Repository{DB: pool}}
	color, icon := "#FFD700", "/icons/gold.svg"
	created, err := service.Create(ctx, domain.CreateInput{
		Code: "GOLD_18", Title: "Gold", Color: &color, IconURL: &icon,
		Priority: nullable.NewNullableWithValue(int32(7)),
	})
	if err != nil || !created.IsActive || created.Priority != 7 {
		t.Fatalf("creation defaults: %+v, %v", created, err)
	}
	if counter.Count.Load() != 1 {
		t.Fatal("single creation performed extra queries")
	}
	counter.Count.Store(0)
	updated, err := service.Update(ctx, created.ID, domain.Changes{Title: nullable.NewNullableWithValue("Updated")})
	if err != nil || updated.Title != "Updated" || !updated.IsActive || updated.Priority != 7 ||
		updated.Color == nil || *updated.Color != color || updated.IconURL == nil || *updated.IconURL != icon ||
		updated.Code != created.Code || !updated.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("omitted fields changed: %+v, %v", updated, err)
	}
	if counter.Count.Load() != 1 || pool.Stat().AcquiredConns() != 0 {
		t.Fatal("partial update must be one query and release its connection")
	}
	updated, err = service.Update(ctx, created.ID, domain.Changes{
		IsActive: nullable.NewNullableWithValue(false), Priority: nullable.NewNullableWithValue(int32(0)),
		Color: nullable.NewNullNullable[string](), IconURL: nullable.NewNullNullable[string](),
	})
	if err != nil || updated.IsActive || updated.Priority != 0 || updated.Color != nil || updated.IconURL != nil || updated.Title != "Updated" {
		t.Fatalf("explicit false/zero/null lost: %+v, %v", updated, err)
	}
	counter.Count.Store(0)
	if _, err := service.Update(ctx, created.ID, domain.Changes{}); !errors.Is(err, domain.ErrInvalidInput) || counter.Count.Load() != 0 {
		t.Fatalf("empty patch must fail before storage: %v", err)
	}
	byID, err := service.GetByID(ctx, created.ID)
	if err != nil || byID.IsActive || byID.Title != "Updated" {
		t.Fatalf("read must include inactive records: %+v, %v", byID, err)
	}
	byCode, err := service.GetByCode(ctx, created.Code)
	if err != nil || byCode.ID != created.ID {
		t.Fatalf("code read: %+v, %v", byCode, err)
	}
	if _, err := service.GetByCode(ctx, "gold_18"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("code identity must stay case-sensitive: %v", err)
	}
	_, err = service.Create(ctx, domain.CreateInput{Code: created.Code, Title: "Duplicate"})
	var conflict *pgconn.PgError
	if !errors.Is(err, domain.ErrCodeConflict) || !errors.As(err, &conflict) || conflict.Code != "23505" {
		t.Fatalf("conflict lost its domain identity or native cause: %v", err)
	}
	deleted, err := service.Delete(ctx, created.ID)
	if err != nil || deleted.ID != created.ID || deleted.Title != "Updated" {
		t.Fatalf("delete output: %+v, %v", deleted, err)
	}
	if _, err := service.GetByID(ctx, created.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing asset read: %v", err)
	}
	if _, err := service.Update(ctx, created.ID, domain.Changes{Title: nullable.NewNullableWithValue("Missing")}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing asset update: %v", err)
	}
	if _, err := service.Delete(ctx, created.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing asset delete: %v", err)
	}
}

func TestServicePreservesTransactionAndCancellation(t *testing.T) {
	ctx, pool, _ := testutil.Postgres(t)
	rollback := errors.New("rollback changes")
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		service := assetservice.Single{Repository: assetpg.Repository{DB: tx}}
		created, err := service.Create(ctx, domain.CreateInput{Code: "ROLLBACK", Title: "Rollback"})
		if err != nil {
			return err
		}
		if _, err := service.Update(ctx, created.ID, domain.Changes{Title: nullable.NewNullableWithValue("Changed")}); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	service := assetservice.Single{Repository: assetpg.Repository{DB: pool}}
	if _, err := service.GetByCode(ctx, "ROLLBACK"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("service committed a caller-owned transaction: %v", err)
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if _, err := service.Create(canceled, domain.CreateInput{Code: "CANCELED", Title: "Canceled"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("creation lost cancellation: %v", err)
	}
	if _, err := service.GetByCode(ctx, "CANCELED"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("canceled creation persisted: %v", err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("service retained a pooled connection")
	}
}
