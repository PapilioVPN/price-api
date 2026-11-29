//go:build integration

package services_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	providerservice "github.com/PapilioVPN/price-api/internal/modules/sources/providers/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
	providerpg "github.com/PapilioVPN/price-api/internal/modules/sources/providers/infra/postgres"
)

func TestCredentialServiceReplacementAndTransaction(t *testing.T) {
	ctx, pool, counter, groupID := providerFixture(t)
	repository := providerpg.Repository{DB: pool}
	provider, err := repository.Create(ctx, "TEST", domain.Profile{GroupID: groupID, Title: "Test", IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	service := providerservice.Credentials{Repository: repository}
	for _, values := range []map[string]string{
		{"Authorization": "Bearer test-token", "username": "کاربر/a?b"},
		{"token": "replacement"}, {}, nil,
	} {
		counter.Count.Store(0)
		saved, err := service.Set(ctx, provider.ID, values)
		if err != nil || saved.ProviderID != provider.ID || !reflect.DeepEqual(saved.Values, values) {
			t.Fatalf("replace credentials: %v", err)
		}
		assertQueries(t, pool, counter, 1)
		counter.Count.Store(0)
		got, err := service.Get(ctx, provider.ID)
		if err != nil || !reflect.DeepEqual(got, saved) {
			t.Fatalf("read credentials: %v", err)
		}
		assertQueries(t, pool, counter, 1)
	}
	for _, operation := range []func() error{
		func() error { _, err := service.Get(ctx, 999999); return err },
		func() error { _, err := service.Set(ctx, 999999, nil); return err },
	} {
		if err := operation(); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("missing provider: %v", err)
		}
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	owned := providerservice.Credentials{Repository: providerpg.Repository{DB: tx}}
	if _, err := owned.Set(ctx, provider.ID, map[string]string{"token": "pending"}); err != nil {
		t.Fatal(err)
	}
	if got, err := owned.Get(ctx, provider.ID); err != nil || got.Values["token"] != "pending" {
		t.Fatalf("transaction read: %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if got, err := service.Get(ctx, provider.ID); err != nil || got.Values != nil {
		t.Fatalf("service committed caller transaction: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, operation := range []func() error{
		func() error { _, err := service.Get(canceled, provider.ID); return err },
		func() error { _, err := service.Set(canceled, provider.ID, nil); return err },
	} {
		if err := operation(); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation lost: %v", err)
		}
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE providers RENAME COLUMN credentials TO unavailable_credentials"); err != nil {
		t.Fatal(err)
	}
	var native *pgconn.PgError
	if _, err := service.Get(ctx, provider.ID); !errors.As(err, &native) || native.Code != "42703" {
		t.Fatalf("native error lost: %v", err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("service retained a connection")
	}
}

func TestCredentialCollectionServiceUsesNativeSet(t *testing.T) {
	ctx, pool, counter, groupID := providerFixture(t)
	rows, err := pool.Query(ctx, `INSERT INTO providers (group_id, title, code, is_active)
		SELECT $1, 'Provider ' || n, 'C_' || n, FALSE FROM generate_series(1,100) n RETURNING id`, groupID)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	service := providerservice.CredentialCollection{Repository: providerpg.Repository{DB: pool}}
	for _, size := range []int{1, 10, 100} {
		counter.Count.Store(0)
		got, err := service.GetByProviderIDs(ctx, append(append([]int64{}, ids[:size]...), ids[0], 999999))
		if err != nil || len(got) != size {
			t.Fatalf("credential set size %d: count=%d error=%v", size, len(got), err)
		}
		assertQueries(t, pool, counter, 1)
	}
	counter.Count.Store(0)
	if got, err := service.GetByProviderIDs(ctx, nil); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty set: %v", err)
	}
	assertQueries(t, pool, counter, 0)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := service.GetByProviderIDs(canceled, ids); !errors.Is(err, context.Canceled) {
		t.Fatalf("set cancellation lost: %v", err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("set read retained a connection")
	}
}
