//go:build integration

package services_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/oapi-codegen/nullable"

	bubbleservice "github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/domain"
	bubblepg "github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestBubbleServiceLifecycleAndPartialUpdates(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	service := bubbleservice.Single{Repository: bubblepg.Repository{DB: pool}}
	color, icon := "#FFD700", "/icons/bubble.svg"
	created, err := service.Create(ctx, domain.CreateInput{Code: "GOLD", Title: "حباب طلا", Color: &color, IconURL: &icon})
	if err != nil || !created.IsActive || created.Priority != 0 || counter.Count.Load() != 1 {
		t.Fatalf("creation defaults or query count: %+v queries=%d error=%v", created, counter.Count.Load(), err)
	}
	if _, err := service.Update(ctx, created.ID, domain.Changes{Priority: nullable.NewNullableWithValue(int32(7))}); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	updated, err := service.Update(ctx, created.ID, domain.Changes{Title: nullable.NewNullableWithValue("Updated")})
	if err != nil || updated.Title != "Updated" || !updated.IsActive || updated.Priority != 7 || updated.Color == nil || *updated.Color != color ||
		updated.IconURL == nil || *updated.IconURL != icon || updated.Code != created.Code ||
		!updated.CreatedAt.Equal(created.CreatedAt) || !updated.UpdatedAt.After(created.UpdatedAt) || counter.Count.Load() != 1 {
		t.Fatalf("partial update lost omitted fields or performed extra reads: %+v queries=%d error=%v", updated, counter.Count.Load(), err)
	}
	counter.Count.Store(0)
	updated, err = service.Update(ctx, created.ID, domain.Changes{
		IsActive: nullable.NewNullableWithValue(false), Priority: nullable.NewNullableWithValue(int32(0)),
		Color: nullable.NewNullNullable[string](), IconURL: nullable.NewNullNullable[string](),
	})
	if err != nil || updated.IsActive || updated.Priority != 0 || updated.Color != nil || updated.IconURL != nil || updated.Title != "Updated" || counter.Count.Load() != 1 {
		t.Fatalf("explicit false/zero/null lost: %+v queries=%d error=%v", updated, counter.Count.Load(), err)
	}
	updated, err = service.Update(ctx, created.ID, domain.Changes{
		Color: nullable.NewNullableWithValue("#abc"), IconURL: nullable.NewNullableWithValue("/new.svg"),
		IsActive: nullable.NewNullableWithValue(true), Priority: nullable.NewNullableWithValue(int32(7)),
	})
	if err != nil || !updated.IsActive || updated.Priority != 7 || updated.Color == nil || *updated.Color != "#abc" || updated.IconURL == nil || *updated.IconURL != "/new.svg" {
		t.Fatalf("supplied profile fields were lost: %+v, %v", updated, err)
	}
	for name, read := range map[string]func() (domain.Bubble, error){
		"ID":   func() (domain.Bubble, error) { return service.GetByID(ctx, created.ID) },
		"code": func() (domain.Bubble, error) { return service.GetByCode(ctx, created.Code) },
	} {
		counter.Count.Store(0)
		found, err := read()
		if err != nil || found.ID != created.ID || found.Title != "Updated" || counter.Count.Load() != 1 {
			t.Fatalf("%s read: %+v queries=%d error=%v", name, found, counter.Count.Load(), err)
		}
	}
	_, err = service.Create(ctx, domain.CreateInput{Code: created.Code, Title: "Duplicate"})
	var conflict *pgconn.PgError
	if !errors.Is(err, domain.ErrCodeConflict) || !errors.As(err, &conflict) || conflict.Code != "23505" {
		t.Fatalf("duplicate lost its domain error or native cause: %v", err)
	}
	inactive, err := service.Create(ctx, domain.CreateInput{
		Code: "gold", Title: "Independent", IsActive: nullable.NewNullableWithValue(false), Priority: nullable.NewNullableWithValue(int32(-1)),
	})
	if err != nil || inactive.IsActive || inactive.Priority != -1 {
		t.Fatalf("creation lost explicit values or exact code identity: %+v, %v", inactive, err)
	}
	if found, err := service.GetByID(ctx, inactive.ID); err != nil || found.IsActive {
		t.Fatalf("inactive definition was omitted: %+v, %v", found, err)
	}
	if _, err := service.GetByCode(ctx, "Gold"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("wrong-case lookup must not match: %v", err)
	}
	counter.Count.Store(0)
	deleted, err := service.Delete(ctx, created.ID)
	if err != nil || deleted.ID != created.ID || deleted.Title != "Updated" || counter.Count.Load() != 1 {
		t.Fatalf("delete: %+v queries=%d error=%v", deleted, counter.Count.Load(), err)
	}
	for name, operation := range map[string]func() error{
		"read": func() error { _, err := service.GetByID(ctx, created.ID); return err },
		"update": func() error {
			_, err := service.Update(ctx, created.ID, domain.Changes{Title: nullable.NewNullableWithValue("Missing")})
			return err
		},
		"delete": func() error { _, err := service.Delete(ctx, created.ID); return err },
	} {
		if err := operation(); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("single service retained a pooled connection")
	}
}

func TestBubbleServiceRejectsInvalidChangesBeforeStorage(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	service := bubbleservice.Single{Repository: bubblepg.Repository{DB: pool}}
	if _, err := service.Create(ctx, domain.CreateInput{Code: " ", Title: "Invalid"}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("invalid creation: %v", err)
	}
	if _, err := service.Update(ctx, 1, domain.Changes{}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("empty patch: %v", err)
	}
	if counter.Count.Load() != 0 || pool.Stat().AcquiredConns() != 0 {
		t.Fatal("rejected input reached storage")
	}
}

func TestBubbleServiceTransactionAndCancellation(t *testing.T) {
	ctx, pool, _ := testutil.Postgres(t)
	abort := errors.New("abort bubble service changes")
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		service := bubbleservice.Single{Repository: bubblepg.Repository{DB: tx}}
		created, err := service.Create(ctx, domain.CreateInput{Code: "ROLLBACK", Title: "Original"})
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
	service := bubbleservice.Single{Repository: bubblepg.Repository{DB: pool}}
	if _, err := service.GetByCode(ctx, "ROLLBACK"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("service committed the caller's transaction: %v", err)
	}
	created, err := service.Create(ctx, domain.CreateInput{Code: "UNCHANGED", Title: "Original"})
	if err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for name, operation := range map[string]func() error{
		"create": func() error {
			_, err := service.Create(canceled, domain.CreateInput{Code: "CANCELED", Title: "Canceled"})
			return err
		},
		"read": func() error { _, err := service.GetByID(canceled, created.ID); return err },
		"update": func() error {
			_, err := service.Update(canceled, created.ID, domain.Changes{Title: nullable.NewNullableWithValue("Canceled")})
			return err
		},
		"delete": func() error { _, err := service.Delete(canceled, created.ID); return err },
	} {
		if err := operation(); !errors.Is(err, context.Canceled) {
			t.Fatalf("%s lost cancellation: %v", name, err)
		}
	}
	if _, err := service.GetByCode(ctx, "CANCELED"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("canceled creation persisted: %v", err)
	}
	if found, err := service.GetByID(ctx, created.ID); err != nil || found.Title != created.Title || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("cancellation changed data or retained a connection: %+v, %v", found, err)
	}
}
