//go:build integration

package services_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
	loginpg "github.com/PapilioVPN/price-api/internal/modules/sources/logins/infra/postgres"
	providerservice "github.com/PapilioVPN/price-api/internal/modules/sources/providers/app/services"
	providerpg "github.com/PapilioVPN/price-api/internal/modules/sources/providers/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestLoginConfigurationServiceLifecycle(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	var id int64
	if err := pool.QueryRow(ctx, `WITH g AS (INSERT INTO source_groups (title, code) VALUES ('Test', 'TEST') RETURNING id)
		INSERT INTO providers (group_id, title, code) SELECT id, 'Test', 'TEST' FROM g RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	service := services.Single{Repository: loginpg.Repository{DB: pool}}
	credentials := providerservice.Credentials{Repository: providerpg.Repository{DB: pool}}
	if _, err := credentials.Set(ctx, id, map[string]string{"token": "unchanged"}); err != nil {
		t.Fatal(err)
	}
	input := configuration()
	counter.Count.Store(0)
	saved, err := service.Save(ctx, id, input)
	if err != nil || saved.ProviderID != id || !saved.IsActive || saved.Inputs["username"] != input.Inputs["username"] || !reflect.DeepEqual(saved.Steps, input.Steps) {
		t.Fatalf("save login: %v", err)
	}
	if counter.Count.Load() != 1 || pool.Stat().AcquiredConns() != 0 {
		t.Fatal("save did extra queries or retained a connection")
	}
	counter.Count.Store(0)
	if got, err := service.GetByProviderID(ctx, id); err != nil || !reflect.DeepEqual(got, saved) {
		t.Fatalf("read login: %v", err)
	}
	if counter.Count.Load() != 1 || pool.Stat().AcquiredConns() != 0 {
		t.Fatal("read did extra queries or retained a connection")
	}
	input.IsActive, input.AutoLogin.Enabled = false, false
	input.Inputs["username"] = "replacement"
	input.Steps = append(input.Steps, domain.Step{Code: "fallback", Request: input.Steps[0].Request,
		When: &domain.StepCondition{Step: "login", Match: domain.ResponseCondition{Checks: []domain.Check{{
			Selector: input.Steps[0].Capture[0].Selector, Operator: domain.CompareAbsentOrNull}}}},
		Success: input.Steps[0].Success})
	counter.Count.Store(0)
	replaced, err := service.Save(ctx, id, input)
	if err != nil || replaced.IsActive || replaced.AutoLogin.Enabled || replaced.Inputs["username"] != "replacement" || !replaced.CreatedAt.Equal(saved.CreatedAt) || len(replaced.Steps) != 2 {
		t.Fatalf("replace login: %v", err)
	}
	if counter.Count.Load() != 1 {
		t.Fatal("replace performed a preread")
	}
	input.Steps[0].Request.Method = "BAD METHOD"
	counter.Count.Store(0)
	if _, err := service.Save(ctx, id, input); !errors.Is(err, domain.ErrInvalidInput) || counter.Count.Load() != 0 {
		t.Fatalf("invalid save reached storage: %v", err)
	}
	if got, err := service.GetByProviderID(ctx, id); err != nil || !reflect.DeepEqual(got, replaced) {
		t.Fatalf("failed save changed stored configuration: %v", err)
	}
	counter.Count.Store(0)
	if got, err := service.Delete(ctx, id); err != nil || !reflect.DeepEqual(got, replaced) {
		t.Fatalf("delete login: %v", err)
	}
	if counter.Count.Load() != 1 {
		t.Fatal("delete performed a preread")
	}
	if got, err := credentials.Get(ctx, id); err != nil || got.Values["token"] != "unchanged" {
		t.Fatalf("configuration mutations changed credentials: %v", err)
	}
	for _, operation := range []func() error{
		func() error { _, err := service.GetByProviderID(ctx, id); return err },
		func() error { _, err := service.Delete(ctx, id); return err },
	} {
		if err := operation(); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("missing login: %v", err)
		}
	}
	if _, err := service.Save(ctx, 999999, configuration()); !errors.Is(err, domain.ErrProviderNotFound) {
		t.Fatalf("missing provider: %v", err)
	} else {
		var native *pgconn.PgError
		if !errors.As(err, &native) || native.Code != "23503" {
			t.Fatal("native parent error lost")
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := service.Save(canceled, id, configuration()); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	owned := services.Single{Repository: loginpg.Repository{DB: tx}}
	if _, err := owned.Save(ctx, id, configuration()); err != nil {
		t.Fatal(err)
	}
	if _, err := owned.GetByProviderID(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := service.GetByProviderID(ctx, id); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("service committed the caller's transaction: %v", err)
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE logins RENAME COLUMN steps TO unavailable_steps"); err != nil {
		t.Fatal(err)
	}
	var native *pgconn.PgError
	if _, err := service.GetByProviderID(ctx, id); !errors.As(err, &native) || native.Code != "42703" {
		t.Fatalf("native read error lost: %v", err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("service retained a connection")
	}
}

func TestLoginCollectionServiceUsesNativeSets(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	rows, err := pool.Query(ctx, `WITH g AS (INSERT INTO source_groups (title, code) VALUES ('Test', 'TEST') RETURNING id)
		INSERT INTO providers (group_id, title, code) SELECT g.id, 'Provider ' || n, 'P_' || n
		FROM g CROSS JOIN generate_series(1,100) n RETURNING id`)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO logins (provider_id, is_active) SELECT id, FALSE FROM providers"); err != nil {
		t.Fatal(err)
	}
	service := services.Collection{Repository: loginpg.Repository{DB: pool}}
	for _, size := range []int{1, 10, 100} {
		counter.Count.Store(0)
		got, err := service.GetByProviderIDs(ctx, append(append([]int64{}, ids[:size]...), ids[0], 999999))
		if err != nil || len(got) != size || counter.Count.Load() != 1 {
			t.Fatalf("set size %d: count=%d queries=%d error=%v", size, len(got), counter.Count.Load(), err)
		}
		for _, login := range got {
			if login.IsActive {
				t.Fatal("set read changed inactive state")
			}
		}
	}
	counter.Count.Store(0)
	if got, err := service.GetByProviderIDs(ctx, nil); err != nil || got == nil || len(got) != 0 || counter.Count.Load() != 0 {
		t.Fatalf("empty set reached storage: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := service.GetByProviderIDs(canceled, ids); !errors.Is(err, context.Canceled) {
		t.Fatalf("set cancellation lost: %v", err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("set read retained a connection")
	}
}
