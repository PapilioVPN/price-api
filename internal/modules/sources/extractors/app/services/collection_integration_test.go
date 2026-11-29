//go:build integration

package services_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	extractorservice "github.com/PapilioVPN/price-api/internal/modules/sources/extractors/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
	extractorpg "github.com/PapilioVPN/price-api/internal/modules/sources/extractors/infra/postgres"
)

func TestExtractorCollectionServiceNativePathsAndPagination(t *testing.T) {
	ctx, pool, counter, input := extractorFixture(t)
	service := extractorservice.Collection{Repository: extractorpg.Repository{DB: pool}}
	rows, err := pool.Query(ctx, `INSERT INTO fetchers (provider_id, title, code, request, poll_interval_ns)
 SELECT provider_id, 'Request ' || n, 'FETCHER_' || n, request, poll_interval_ns
 FROM fetchers CROSS JOIN generate_series(1,100) AS n WHERE id=$1 RETURNING id`, input.FetcherID)
	if err != nil {
		t.Fatal(err)
	}
	fetcherIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	rows, err = pool.Query(ctx, `INSERT INTO symbols (asset_id, title, code, currency)
 SELECT asset_id, 'Symbol ' || n, 'SYMBOL_' || n, currency FROM symbols
 CROSS JOIN generate_series(1,100) AS n WHERE id=$1 RETURNING id`, input.SymbolID)
	if err != nil {
		t.Fatal(err)
	}
	symbolIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	rows, err = pool.Query(ctx, `INSERT INTO extractors (fetcher_id, symbol_id, title, code, is_active, format, fields)
 SELECT p.fetcher_id, p.symbol_id, 'Extractor ' || n, 'CODE_' || p.fetcher_id || '_' || n, n=1, $3, $4::jsonb
 FROM unnest($1::bigint[], $2::bigint[]) AS p(fetcher_id, symbol_id)
 CROSS JOIN generate_series(1,2) AS n RETURNING id, code`, fetcherIDs, symbolIDs, input.Format, input.Fields)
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
			for _, read := range []func() ([]domain.Extractor, error){
				func() ([]domain.Extractor, error) { return service.GetByIDs(ctx, append(ids, ids[0], 999999)) },
				func() ([]domain.Extractor, error) { return service.GetByCodes(ctx, append(codes, codes[0], "missing")) },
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
				for _, extractor := range got {
					if code, ok := want[extractor.ID]; !ok || code != extractor.Code {
						t.Fatalf("unexpected/duplicate extractor: %+v", extractor)
					}
					delete(want, extractor.ID)
				}
				assertQueries(t, pool, counter, 1)
			}
			counter.Count.Store(0)
			byFetchers, err := service.GetByFetcherIDs(ctx, append(append([]int64{}, fetcherIDs[:size]...), fetcherIDs[0], 999999))
			if err != nil || len(byFetchers) != size*2 {
				t.Fatalf("fetcher set: count=%d error=%v", len(byFetchers), err)
			}
			membership := make(map[int64]int)
			for _, extractor := range byFetchers {
				membership[extractor.FetcherID]++
			}
			for _, id := range fetcherIDs[:size] {
				if membership[id] != 2 {
					t.Fatalf("fetcher %d lost its extractors: %+v", id, membership)
				}
			}
			assertQueries(t, pool, counter, 1)
			counter.Count.Store(0)
			bySymbols, err := service.GetBySymbolIDs(ctx, append(append([]int64{}, symbolIDs[:size]...), symbolIDs[0], 999999))
			if err != nil || len(bySymbols) != size*2 {
				t.Fatalf("symbol set: count=%d error=%v", len(bySymbols), err)
			}
			membership = make(map[int64]int)
			for _, item := range bySymbols {
				membership[item.SymbolID]++
			}
			for _, id := range symbolIDs[:size] {
				if membership[id] != 2 {
					t.Fatalf("symbol %d lost mappings: %+v", id, membership)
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
	for i, extractor := range page.Items {
		if extractor.ID != allIDs[3+i] {
			t.Fatalf("incorrect page bounds: %+v", page.Items)
		}
	}
	assertQueries(t, pool, counter, 2)
	query, active := "eXtRaCtOr", false
	page, err = service.List(ctx, domain.ListInput{Page: 1, PerPage: 3, FetcherID: &fetcherIDs[0], SymbolID: &symbolIDs[0], Query: &query, IsActive: &active})
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].IsActive || page.Items[0].FetcherID != fetcherIDs[0] {
		t.Fatalf("combined filters: %+v, %v", page, err)
	}
	page, err = service.List(ctx, domain.ListInput{Page: 2, PerPage: 3, FetcherID: &fetcherIDs[0], SymbolID: &symbolIDs[0], Query: &query, IsActive: &active})
	if err != nil || page.Total != 1 || page.Items == nil || len(page.Items) != 0 {
		t.Fatalf("empty page lost total: %+v, %v", page, err)
	}
	counter.Count.Store(0)
	children, err := service.GetByFetcherID(ctx, fetcherIDs[0])
	if err != nil || len(children) != 2 || children[0].ID >= children[1].ID || children[0].FetcherID != fetcherIDs[0] ||
		children[1].FetcherID != fetcherIDs[0] || children[0].IsActive == children[1].IsActive {
		t.Fatalf("one-fetcher read lost membership/order/inactive state: %+v, %v", children, err)
	}
	assertQueries(t, pool, counter, 1)
	if got, err := service.GetByFetcherID(ctx, 999999); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("missing fetcher contributed extractors: %+v, %v", got, err)
	}
	counter.Count.Store(0)
	children, err = service.GetBySymbolID(ctx, symbolIDs[0])
	if err != nil || len(children) != 2 || children[0].ID >= children[1].ID || children[0].SymbolID != symbolIDs[0] || children[1].SymbolID != symbolIDs[0] || children[0].IsActive == children[1].IsActive {
		t.Fatalf("symbol children: %+v, %v", children, err)
	}
	assertQueries(t, pool, counter, 1)
	if got, err := service.GetBySymbolID(ctx, 999999); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("missing symbol: %+v, %v", got, err)
	}
	counter.Count.Store(0)
	for _, read := range []func() ([]domain.Extractor, error){
		func() ([]domain.Extractor, error) { return service.GetByIDs(ctx, nil) },
		func() ([]domain.Extractor, error) { return service.GetByCodes(ctx, nil) },
		func() ([]domain.Extractor, error) { return service.GetByFetcherIDs(ctx, nil) },
		func() ([]domain.Extractor, error) { return service.GetBySymbolIDs(ctx, nil) },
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
		func() error { _, err := service.GetByFetcherID(canceled, fetcherIDs[0]); return err },
		func() error { _, err := service.GetByFetcherIDs(canceled, fetcherIDs); return err },
		func() error { _, err := service.GetBySymbolID(canceled, symbolIDs[0]); return err },
		func() error { _, err := service.GetBySymbolIDs(canceled, symbolIDs); return err },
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
