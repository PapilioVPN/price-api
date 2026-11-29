//go:build integration

package services_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	fetcherservice "github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/domain"
	fetcherpg "github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/infra/postgres"
)

func TestFetcherCollectionServiceNativePathsAndPagination(t *testing.T) {
	ctx, pool, counter, input := fetcherFixture(t)
	service := fetcherservice.Collection{Repository: fetcherpg.Repository{DB: pool}}
	rows, err := pool.Query(ctx, `INSERT INTO providers (group_id, title, code)
		SELECT p.group_id, 'Provider ' || n, 'PROVIDER_' || n
		FROM providers p CROSS JOIN generate_series(1, 100) AS n WHERE p.id = $1 RETURNING id`, input.ProviderID)
	if err != nil {
		t.Fatal(err)
	}
	providerIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	rows, err = pool.Query(ctx, `INSERT INTO fetchers (provider_id, code, title, is_active, request, poll_interval_ns)
		SELECT p.id, p.code || '_' || n, 'Fetcher ' || n, n = 1, $2::jsonb, $3
		FROM providers p CROSS JOIN generate_series(1, 2) AS n
		WHERE p.id = ANY($1::bigint[]) RETURNING id, code`, providerIDs, input.Request, int64(input.PollInterval))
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
			for _, read := range []func() ([]domain.Fetcher, error){
				func() ([]domain.Fetcher, error) { return service.GetByIDs(ctx, append(ids, ids[0], 999999)) },
				func() ([]domain.Fetcher, error) { return service.GetByCodes(ctx, append(codes, codes[0], "missing")) },
			} {
				counter.Count.Store(0)
				got, err := read()
				if err != nil || len(got) != size {
					t.Fatalf("set read: count=%d error=%v", len(got), err)
				}
				want := make(map[int64]string)
				for i := range ids {
					want[ids[i]] = codes[i]
				}
				for _, fetcher := range got {
					if code, ok := want[fetcher.ID]; !ok || code != fetcher.Code {
						t.Fatalf("unexpected/duplicate fetcher: %+v", fetcher)
					}
					delete(want, fetcher.ID)
				}
				assertQueries(t, pool, counter, 1)
			}
			counter.Count.Store(0)
			byProviders, err := service.GetByProviderIDs(ctx, append(append([]int64{}, providerIDs[:size]...), providerIDs[0], 999999))
			if err != nil || len(byProviders) != size*2 {
				t.Fatalf("provider set: count=%d error=%v", len(byProviders), err)
			}
			membership := make(map[int64]int)
			for _, fetcher := range byProviders {
				membership[fetcher.ProviderID]++
			}
			for _, id := range providerIDs[:size] {
				if membership[id] != 2 {
					t.Fatalf("provider %d lost its fetchers: %+v", id, membership)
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
	for i, fetcher := range page.Items {
		if fetcher.ID != allIDs[3+i] {
			t.Fatalf("incorrect page bounds: %+v", page.Items)
		}
	}
	assertQueries(t, pool, counter, 2)
	query, active := "fEtChEr", false
	page, err = service.List(ctx, domain.ListInput{Page: 1, PerPage: 3, ProviderID: &providerIDs[0], Query: &query, IsActive: &active})
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].IsActive || page.Items[0].ProviderID != providerIDs[0] {
		t.Fatalf("combined filters: %+v, %v", page, err)
	}
	page, err = service.List(ctx, domain.ListInput{Page: 2, PerPage: 3, ProviderID: &providerIDs[0], Query: &query, IsActive: &active})
	if err != nil || page.Total != 1 || page.Items == nil || len(page.Items) != 0 {
		t.Fatalf("empty page lost total: %+v, %v", page, err)
	}
	counter.Count.Store(0)
	children, err := service.GetByProviderID(ctx, providerIDs[0])
	if err != nil || len(children) != 2 || children[0].ID >= children[1].ID || children[0].ProviderID != providerIDs[0] ||
		children[1].ProviderID != providerIDs[0] || children[0].IsActive == children[1].IsActive {
		t.Fatalf("one-provider read lost membership/order/inactive state: %+v, %v", children, err)
	}
	assertQueries(t, pool, counter, 1)
	if got, err := service.GetByProviderID(ctx, 999999); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("missing provider contributed fetchers: %+v, %v", got, err)
	}
	counter.Count.Store(0)
	for _, read := range []func() ([]domain.Fetcher, error){
		func() ([]domain.Fetcher, error) { return service.GetByIDs(ctx, nil) },
		func() ([]domain.Fetcher, error) { return service.GetByCodes(ctx, nil) },
		func() ([]domain.Fetcher, error) { return service.GetByProviderIDs(ctx, nil) },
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
		func() error { _, err := service.GetByProviderID(canceled, providerIDs[0]); return err },
		func() error { _, err := service.GetByProviderIDs(canceled, providerIDs); return err },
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
