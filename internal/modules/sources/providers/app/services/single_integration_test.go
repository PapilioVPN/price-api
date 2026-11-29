//go:build integration

package services_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oapi-codegen/nullable"

	groupservice "github.com/PapilioVPN/price-api/internal/modules/sources/groups/app/services"
	groupdomain "github.com/PapilioVPN/price-api/internal/modules/sources/groups/domain"
	grouppg "github.com/PapilioVPN/price-api/internal/modules/sources/groups/infra/postgres"
	providerservice "github.com/PapilioVPN/price-api/internal/modules/sources/providers/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
	providerpg "github.com/PapilioVPN/price-api/internal/modules/sources/providers/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func providerFixture(t *testing.T) (context.Context, *pgxpool.Pool, *testutil.QueryCounter, int64) {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	var groupID int64
	if err := pool.QueryRow(ctx, "INSERT INTO source_groups (title, code) VALUES ('Domestic', 'DOMESTIC') RETURNING id").Scan(&groupID); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	return ctx, pool, counter, groupID
}

func assertQueries(t *testing.T, pool *pgxpool.Pool, counter *testutil.QueryCounter, want int64) {
	t.Helper()
	if got := counter.Count.Load(); got != want || pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("queries=%d want=%d acquired=%d", got, want, pool.Stat().AcquiredConns())
	}
}

func TestProviderServiceLifecycleAndTransfer(t *testing.T) {
	ctx, pool, counter, groupID := providerFixture(t)
	repository := providerpg.Repository{DB: pool}
	service := providerservice.Single{Repository: repository}
	website, icon, color := "https://example.test", "/icons/union.svg", "#ABCDEF"
	input := domain.CreateInput{GroupID: groupID, Title: "اتحادیه", Code: "UNION",
		WebsiteURL: &website, IconURL: &icon, Color: &color}
	created, err := service.Create(ctx, input)
	if err != nil || !created.IsActive || created.GroupID != groupID || created.Code != input.Code {
		t.Fatalf("create defaults or identity: %+v, %v", created, err)
	}
	assertQueries(t, pool, counter, 1)
	counter.Count.Store(0)
	updated, err := service.Update(ctx, created.ID, domain.Changes{Title: nullable.NewNullableWithValue("Updated")})
	if err != nil || updated.Title != "Updated" || !updated.IsActive || updated.GroupID != groupID ||
		updated.Code != created.Code || !updated.CreatedAt.Equal(created.CreatedAt) ||
		updated.WebsiteURL == nil || *updated.WebsiteURL != website || updated.IconURL == nil || *updated.IconURL != icon ||
		updated.Color == nil || *updated.Color != color {
		t.Fatalf("patch changed omitted fields or identity: %+v, %v", updated, err)
	}
	assertQueries(t, pool, counter, 1)
	counter.Count.Store(0)
	updated, err = service.Update(ctx, created.ID, domain.Changes{IsActive: nullable.NewNullableWithValue(false),
		WebsiteURL: nullable.NewNullNullable[string](), IconURL: nullable.NewNullNullable[string](), Color: nullable.NewNullNullable[string]()})
	if err != nil || updated.IsActive || updated.WebsiteURL != nil || updated.IconURL != nil || updated.Color != nil {
		t.Fatalf("false/null patch: %+v, %v", updated, err)
	}
	assertQueries(t, pool, counter, 1)
	groups := groupservice.Single{Repository: grouppg.Repository{DB: pool}, Providers: repository}
	if _, err := groups.Delete(ctx, groupID); !errors.Is(err, groupdomain.ErrInUse) {
		t.Fatalf("inactive provider must still block group deletion: %v", err)
	}
	var otherGroupID int64
	if err := pool.QueryRow(ctx, "INSERT INTO source_groups (title, code) VALUES ('World', 'WORLD') RETURNING id").Scan(&otherGroupID); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	updated, err = service.Update(ctx, created.ID, domain.Changes{GroupID: nullable.NewNullableWithValue(otherGroupID)})
	if err != nil || updated.GroupID != otherGroupID || updated.Title != "Updated" || updated.Code != created.Code || updated.IsActive {
		t.Fatalf("transfer changed unrelated fields: %+v, %v", updated, err)
	}
	assertQueries(t, pool, counter, 1)
	if _, err := groups.Delete(ctx, groupID); err != nil {
		t.Fatalf("old group remained blocked after transfer: %v", err)
	}
	for _, read := range []func() (domain.Provider, error){
		func() (domain.Provider, error) { return service.GetByID(ctx, created.ID) },
		func() (domain.Provider, error) { return service.GetByCode(ctx, created.Code) },
	} {
		counter.Count.Store(0)
		got, err := read()
		if err != nil || !reflect.DeepEqual(got, updated) {
			t.Fatalf("inactive read: %+v, %v", got, err)
		}
		assertQueries(t, pool, counter, 1)
	}
	input.GroupID, input.Code, input.IsActive = otherGroupID, "EXPLICIT_FALSE", nullable.NewNullableWithValue(false)
	if got, err := service.Create(ctx, input); err != nil || got.IsActive {
		t.Fatalf("create lost explicit false: %+v, %v", got, err)
	}
	counter.Count.Store(0)
	deleted, err := service.Delete(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(deleted, updated) {
		t.Fatalf("deleted output: %+v, %v", deleted, err)
	}
	assertQueries(t, pool, counter, 1)
	for _, read := range []func() (domain.Provider, error){
		func() (domain.Provider, error) { return service.GetByID(ctx, created.ID) },
		func() (domain.Provider, error) { return service.GetByCode(ctx, "union") },
		func() (domain.Provider, error) {
			return service.Update(ctx, created.ID, domain.Changes{Title: nullable.NewNullableWithValue("Missing")})
		},
		func() (domain.Provider, error) { return service.Delete(ctx, created.ID) },
	} {
		if _, err := read(); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("missing provider: %v", err)
		}
	}
}

func TestProviderServicePreservesFailuresAndTransactions(t *testing.T) {
	ctx, pool, counter, groupID := providerFixture(t)
	service := providerservice.Single{Repository: providerpg.Repository{DB: pool}}
	input := domain.CreateInput{GroupID: groupID, Code: "SOURCE", Title: "Provider"}
	created, err := service.Create(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.Create(ctx, input)
	var native *pgconn.PgError
	if !errors.Is(err, domain.ErrCodeConflict) || !errors.As(err, &native) || native.Code != "23505" {
		t.Fatalf("conflict lost native cause: %v", err)
	}
	input.GroupID, input.Code = groupID+1000, "ORPHAN"
	for _, write := range []func() error{
		func() error { _, err := service.Create(ctx, input); return err },
		func() error {
			_, err := service.Update(ctx, created.ID, domain.Changes{GroupID: nullable.NewNullableWithValue(input.GroupID)})
			return err
		},
	} {
		counter.Count.Store(0)
		if err := write(); !errors.Is(err, domain.ErrGroupNotFound) || !errors.As(err, &native) || native.Code != "23503" {
			t.Fatalf("missing group lost native cause: %v", err)
		}
		assertQueries(t, pool, counter, 1)
	}
	unchanged, err := service.GetByID(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(unchanged, created) {
		t.Fatalf("failed transfer changed state: %+v, %v", unchanged, err)
	}
	input.GroupID = groupID
	abort := errors.New("abort changes")
	for code, rollback := range map[string]bool{"ROLLBACK": true, "COMMIT": false} {
		input.Code = code
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			owned := providerservice.Single{Repository: providerpg.Repository{DB: tx}}
			provider, err := owned.Create(ctx, input)
			if err != nil {
				return err
			}
			if _, err := owned.Update(ctx, provider.ID, domain.Changes{Title: nullable.NewNullableWithValue("Changed")}); err != nil {
				return err
			}
			if rollback {
				return abort
			}
			return nil
		})
		if rollback && !errors.Is(err, abort) || !rollback && err != nil {
			t.Fatalf("caller transaction: %v", err)
		}
		got, err := service.GetByCode(ctx, code)
		if rollback && !errors.Is(err, domain.ErrNotFound) || !rollback && (err != nil || got.Title != "Changed") {
			t.Fatalf("caller completion ignored: %+v, %v", got, err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	input.Code = "CANCELED"
	for _, call := range []func() error{
		func() error { _, err := service.Create(canceled, input); return err },
		func() error { _, err := service.GetByID(canceled, created.ID); return err },
		func() error { _, err := service.GetByCode(canceled, created.Code); return err },
		func() error {
			_, err := service.Update(canceled, created.ID, domain.Changes{Title: nullable.NewNullableWithValue("Canceled")})
			return err
		},
		func() error { _, err := service.Delete(canceled, created.ID); return err },
	} {
		if err := call(); !errors.Is(err, context.Canceled) {
			t.Fatalf("service lost cancellation: %v", err)
		}
	}
	if _, err := service.GetByCode(ctx, input.Code); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("canceled insert persisted: %v", err)
	}
	if got, err := service.GetByID(ctx, created.ID); err != nil || !reflect.DeepEqual(got, created) {
		t.Fatalf("canceled mutations changed provider: %+v, %v", got, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("service retained a pooled connection")
	}
}
