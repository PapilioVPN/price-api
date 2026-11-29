//go:build integration

package services_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	providerservice "github.com/PapilioVPN/price-api/internal/modules/sources/providers/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
	providerpg "github.com/PapilioVPN/price-api/internal/modules/sources/providers/infra/postgres"
)

func TestProviderCollectionServiceNativePathsAndPagination(t *testing.T) {
	ctx, pool, counter, _ := providerFixture(t)
	service := providerservice.Collection{Repository: providerpg.Repository{DB: pool}}
	rows, err := pool.Query(ctx, `INSERT INTO source_groups (title, code)
		SELECT 'Group ' || n, 'GROUP_' || n FROM generate_series(1, 100) AS n RETURNING id`)
	if err != nil {
		t.Fatal(err)
	}
	groupIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	rows, err = pool.Query(ctx, `INSERT INTO providers (group_id, code, title, is_active)
		SELECT g.id, g.code || '_' || n, 'Provider ' || n, n = 1
		FROM source_groups g CROSS JOIN generate_series(1, 2) AS n
		WHERE g.id = ANY($1::bigint[]) RETURNING id, code`, groupIDs)
	if err != nil {
		t.Fatal(err)
	}
	type identity struct {
		ID   int64
		Code string
	}
	identities, err := pgx.CollectRows(rows, pgx.RowToStructByPos[identity])
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 10, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			ids, codes := make([]int64, size, size+2), make([]string, size, size+2)
			for i := range ids {
				ids[i], codes[i] = identities[i].ID, identities[i].Code
			}
			for _, read := range []func() ([]domain.Provider, error){
				func() ([]domain.Provider, error) { return service.GetByIDs(ctx, append(ids, ids[0], 999999)) },
				func() ([]domain.Provider, error) { return service.GetByCodes(ctx, append(codes, codes[0], "missing")) },
			} {
				counter.Count.Store(0)
				got, err := read()
				if err != nil || len(got) != size {
					t.Fatalf("set read: count=%d error=%v", len(got), err)
				}
				want := make(map[int64]string, size)
				for i := range ids {
					want[ids[i]] = codes[i]
				}
				for _, provider := range got {
					if code, ok := want[provider.ID]; !ok || code != provider.Code {
						t.Fatalf("unexpected/duplicate provider: %+v", provider)
					}
					delete(want, provider.ID)
				}
				assertQueries(t, pool, counter, 1)
			}
			counter.Count.Store(0)
			byGroups, err := service.GetByGroupIDs(ctx, append(append([]int64{}, groupIDs[:size]...), groupIDs[0], 999999))
			if err != nil || len(byGroups) != size*2 {
				t.Fatalf("group set: count=%d error=%v", len(byGroups), err)
			}
			membership := make(map[int64]int, size)
			for _, provider := range byGroups {
				membership[provider.GroupID]++
			}
			for _, id := range groupIDs[:size] {
				if membership[id] != 2 {
					t.Fatalf("group %d lost its providers: %+v", id, membership)
				}
			}
			assertQueries(t, pool, counter, 1)
			counter.Count.Store(0)
			page, err := service.List(ctx, domain.ListInput{Page: 1, PerPage: size})
			if err != nil || len(page.Items) != size || page.Total != 200 {
				t.Fatalf("page: %+v, %v", page, err)
			}
			assertQueries(t, pool, counter, 2)
		})
	}
	allIDs := make([]int64, len(identities))
	for i, item := range identities {
		allIDs[i] = item.ID
	}
	slices.Sort(allIDs)
	counter.Count.Store(0)
	page, err := service.List(ctx, domain.ListInput{Page: 2, PerPage: 3})
	if err != nil || page.Total != 200 || len(page.Items) != 3 {
		t.Fatalf("second page: %+v, %v", page, err)
	}
	for i, provider := range page.Items {
		if provider.ID != allIDs[3+i] {
			t.Fatalf("service converted page bounds incorrectly: %+v", page.Items)
		}
	}
	assertQueries(t, pool, counter, 2)
	query, active := "pRoViDeR", false
	page, err = service.List(ctx, domain.ListInput{Page: 1, PerPage: 3, GroupID: &groupIDs[0], Query: &query, IsActive: &active})
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].IsActive || page.Items[0].GroupID != groupIDs[0] {
		t.Fatalf("combined filters: %+v, %v", page, err)
	}
	page, err = service.List(ctx, domain.ListInput{Page: 2, PerPage: 3, GroupID: &groupIDs[0], Query: &query, IsActive: &active})
	if err != nil || page.Total != 1 || page.Items == nil || len(page.Items) != 0 {
		t.Fatalf("empty page lost total: %+v, %v", page, err)
	}
	counter.Count.Store(0)
	children, err := service.GetByGroupID(ctx, groupIDs[0])
	if err != nil || len(children) != 2 || children[0].ID >= children[1].ID ||
		children[0].GroupID != groupIDs[0] || children[1].GroupID != groupIDs[0] || children[0].IsActive == children[1].IsActive {
		t.Fatalf("one-group read lost order/membership/inactive record: %+v, %v", children, err)
	}
	assertQueries(t, pool, counter, 1)
	if got, err := service.GetByGroupID(ctx, 999999); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("missing group contributed providers: %+v, %v", got, err)
	}
	counter.Count.Store(0)
	for _, read := range []func() ([]domain.Provider, error){
		func() ([]domain.Provider, error) { return service.GetByIDs(ctx, nil) },
		func() ([]domain.Provider, error) { return service.GetByCodes(ctx, nil) },
		func() ([]domain.Provider, error) { return service.GetByGroupIDs(ctx, nil) },
	} {
		if got, err := read(); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("empty set: %+v, %v", got, err)
		}
	}
	assertQueries(t, pool, counter, 0)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, read := range []func() error{
		func() error { _, err := service.GetByIDs(canceled, []int64{identities[0].ID}); return err },
		func() error { _, err := service.GetByCodes(canceled, []string{identities[0].Code}); return err },
		func() error { _, err := service.GetByGroupID(canceled, groupIDs[0]); return err },
		func() error { _, err := service.GetByGroupIDs(canceled, groupIDs); return err },
		func() error { _, err := service.List(canceled, domain.ListInput{Page: 1, PerPage: 1}); return err },
	} {
		if err := read(); !errors.Is(err, context.Canceled) {
			t.Fatalf("read lost cancellation: %v", err)
		}
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("collection retained a connection")
	}
}
