//go:build integration

package postgres_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
)

func TestExtractorCollectionQueryCounts(t *testing.T) {
	ctx, pool, repo, counter, fetcherID, symbolID := extractorFixture(t)
	rows, err := pool.Query(ctx, `INSERT INTO fetchers (provider_id, title, code, request, poll_interval_ns)
 SELECT provider_id, 'Request ' || n, 'FETCHER_' || n, request, poll_interval_ns
 FROM fetchers CROSS JOIN generate_series(1,100) AS n WHERE id=$1 RETURNING id`, fetcherID)
	if err != nil {
		t.Fatal(err)
	}
	fetcherIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	rows, err = pool.Query(ctx, `INSERT INTO symbols (asset_id, title, code, currency)
 SELECT asset_id, 'Symbol ' || n, 'SYMBOL_' || n, currency FROM symbols
 CROSS JOIN generate_series(1,100) AS n WHERE id=$1 RETURNING id`, symbolID)
	if err != nil {
		t.Fatal(err)
	}
	symbolIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	profile := extractorProfile()
	rows, err = pool.Query(ctx, `INSERT INTO extractors (fetcher_id, symbol_id, title, code, is_active, format, fields)
 SELECT p.fetcher_id, p.symbol_id, 'Extractor ' || n, 'CODE_' || p.fetcher_id || '_' || n, n=1, $3, $4::jsonb
 FROM unnest($1::bigint[], $2::bigint[]) AS p(fetcher_id, symbol_id)
 CROSS JOIN generate_series(1,2) AS n RETURNING id, code`, fetcherIDs, symbolIDs, profile.Format, profile.Fields)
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
			for name, read := range map[string]func() ([]domain.Extractor, error){
				"IDs":   func() ([]domain.Extractor, error) { return repo.GetByIDs(ctx, append(ids, ids[0], -1)) },
				"codes": func() ([]domain.Extractor, error) { return repo.GetByCodes(ctx, append(codes, codes[0], "missing")) },
			} {
				counter.Count.Store(0)
				got, err := read()
				if err != nil || len(got) != size {
					t.Fatalf("%s set: count=%d error=%v", name, len(got), err)
				}
				want := make(map[int64]string, size)
				for i := range ids {
					want[ids[i]] = codes[i]
				}
				for _, extractor := range got {
					if code, ok := want[extractor.ID]; !ok || code != extractor.Code || extractor.Format != profile.Format || !reflect.DeepEqual(extractor.Fields, profile.Fields) {
						t.Fatalf("%s returned unexpected/duplicate/incomplete extractor: %+v", name, extractor)
					}
					delete(want, extractor.ID)
				}
				assertQueries(t, pool, counter, 1)
			}
			for name, read := range map[string]func() ([]domain.Extractor, error){
				"fetchers": func() ([]domain.Extractor, error) {
					return repo.GetByFetcherIDs(ctx, append(append([]int64{}, fetcherIDs[:size]...), fetcherIDs[0], -1))
				},
				"symbols": func() ([]domain.Extractor, error) {
					return repo.GetBySymbolIDs(ctx, append(append([]int64{}, symbolIDs[:size]...), symbolIDs[0], -1))
				},
			} {
				counter.Count.Store(0)
				got, err := read()
				if err != nil || len(got) != size*2 {
					t.Fatalf("%s set: count=%d error=%v", name, len(got), err)
				}
				want := make(map[int64]int64, size)
				for i := range size {
					want[fetcherIDs[i]] = symbolIDs[i]
				}
				membership := make(map[int64]int, size)
				for _, item := range got {
					if id, ok := want[item.FetcherID]; !ok || id != item.SymbolID {
						t.Fatalf("%s lost membership: %+v", name, item)
					}
					membership[item.FetcherID]++
				}
				for _, id := range fetcherIDs[:size] {
					if membership[id] != 2 {
						t.Fatalf("%s lost mappings for fetcher %d: %+v", name, id, membership)
					}
				}
				assertQueries(t, pool, counter, 1)
			}
			counter.Count.Store(0)
			page, err := repo.List(ctx, domain.Filter{Limit: size})
			if err != nil || len(page.Items) != size || page.Total != 200 ||
				!slices.IsSortedFunc(page.Items, func(a, b domain.Extractor) int { return cmp.Compare(a.ID, b.ID) }) {
				t.Fatalf("page bounds/order/total: %+v, %v", page, err)
			}
			assertQueries(t, pool, counter, 2)
		})
	}
	counter.Count.Store(0)
	for _, read := range []func() ([]domain.Extractor, error){
		func() ([]domain.Extractor, error) { return repo.GetByIDs(ctx, nil) },
		func() ([]domain.Extractor, error) { return repo.GetByCodes(ctx, []string{}) },
		func() ([]domain.Extractor, error) { return repo.GetByFetcherIDs(ctx, nil) },
		func() ([]domain.Extractor, error) { return repo.GetBySymbolIDs(ctx, nil) },
	} {
		if got, err := read(); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("empty set: %+v, %v", got, err)
		}
	}
	assertQueries(t, pool, counter, 0)
	for _, read := range []func() ([]domain.Extractor, error){
		func() ([]domain.Extractor, error) { return repo.GetByIDs(ctx, []int64{-1}) },
		func() ([]domain.Extractor, error) {
			return repo.GetByCodes(ctx, []string{strings.ToLower(identities[0].Code)})
		},
		func() ([]domain.Extractor, error) { return repo.GetByFetcherIDs(ctx, []int64{-1}) },
		func() ([]domain.Extractor, error) { return repo.GetBySymbolIDs(ctx, []int64{-1}) },
	} {
		counter.Count.Store(0)
		if got, err := read(); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("set without matches: %+v, %v", got, err)
		}
		assertQueries(t, pool, counter, 1)
	}
}

func TestExtractorFiltersAndFetcherReads(t *testing.T) {
	ctx, pool, repo, counter, fetcherID, symbolID := extractorFixture(t)
	var otherFetcherID, otherSymbolID int64
	if err := pool.QueryRow(ctx, `INSERT INTO fetchers (provider_id, title, code, request, poll_interval_ns)
 SELECT provider_id, 'Other request', 'OTHER', request, poll_interval_ns FROM fetchers WHERE id=$1 RETURNING id`, fetcherID).Scan(&otherFetcherID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO symbols (asset_id, title, code, currency)
 SELECT asset_id, 'Other symbol', 'OTHER', currency FROM symbols WHERE id=$1 RETURNING id`, symbolID).Scan(&otherSymbolID); err != nil {
		t.Fatal(err)
	}
	profile := extractorProfile()
	if _, err := pool.Exec(ctx, `INSERT INTO extractors (fetcher_id, symbol_id, title, code, is_active, format, fields) VALUES
 ($1, $3, $5, 'GOLD', false, $6, $7), ($2, $4, 'Silver', 'SILVER', true, $6, $7),
 ($1, $4, 'Gold', 'gold', true, $6, $7), ($2, $3, 'Other gold', 'GLOBAL_GOLD', true, $6, $7)`,
		fetcherID, otherFetcherID, symbolID, otherSymbolID, "Gold 50%_\\", profile.Format, profile.Fields); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	page, err := repo.List(ctx, domain.Filter{Limit: 2, Offset: 1})
	if err != nil || page.Total != 4 || len(page.Items) != 2 || page.Items[0].Code != "SILVER" || page.Items[1].Code != "gold" {
		t.Fatalf("page ordering/bounds: %+v, %v", page, err)
	}
	assertQueries(t, pool, counter, 2)
	query, active := "GoLd", false
	page, err = repo.List(ctx, domain.Filter{Limit: 10, FetcherID: &fetcherID, SymbolID: &symbolID, Query: &query, IsActive: &active})
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].Code != "GOLD" {
		t.Fatalf("combined filters: %+v, %v", page, err)
	}
	page, err = repo.List(ctx, domain.Filter{Limit: 10, Offset: 100, FetcherID: &fetcherID, SymbolID: &symbolID, Query: &query, IsActive: &active})
	if err != nil || page.Total != 1 || page.Items == nil || len(page.Items) != 0 {
		t.Fatalf("empty page lost total: %+v, %v", page, err)
	}
	for query, want := range map[string]int64{"%_\\": 1, "x' OR true--": 0, "GLOBAL_": 1} {
		page, err := repo.List(ctx, domain.Filter{Limit: 10, Query: &query})
		if err != nil || page.Total != want || page.Items == nil || int64(len(page.Items)) != want {
			t.Fatalf("literal/parameterized search %q: %+v, %v", query, page, err)
		}
	}
	counter.Count.Store(0)
	got, err := repo.GetByFetcherID(ctx, fetcherID)
	if err != nil || len(got) != 2 || got[0].Code != "GOLD" || got[1].Code != "gold" ||
		got[0].FetcherID != fetcherID || got[1].FetcherID != fetcherID || got[0].IsActive {
		t.Fatalf("fetcher read lost membership/order/inactive state: %+v, %v", got, err)
	}
	assertQueries(t, pool, counter, 1)
	counter.Count.Store(0)
	if got, err := repo.GetByFetcherID(ctx, -1); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("missing fetcher: %+v, %v", got, err)
	}
	assertQueries(t, pool, counter, 1)

	counter.Count.Store(0)
	bySymbol, err := repo.GetBySymbolID(ctx, symbolID)
	if err != nil || len(bySymbol) != 2 || bySymbol[0].Code != "GOLD" || bySymbol[1].Code != "GLOBAL_GOLD" ||
		bySymbol[0].SymbolID != symbolID || bySymbol[1].SymbolID != symbolID || bySymbol[0].IsActive {
		t.Fatalf("symbol read: %+v, %v", bySymbol, err)
	}
	assertQueries(t, pool, counter, 1)
	counter.Count.Store(0)
	if got, err := repo.GetBySymbolID(ctx, -1); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("missing symbol: %+v, %v", got, err)
	}
	assertQueries(t, pool, counter, 1)
}

func TestExtractorCancellationAndReadFailures(t *testing.T) {
	ctx, pool, repo, _, fetcherID, symbolID := extractorFixture(t)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for name, read := range map[string]func() error{
		"ID":       func() error { _, err := repo.GetByID(canceled, 1); return err },
		"code":     func() error { _, err := repo.GetByCode(canceled, "CODE"); return err },
		"IDs":      func() error { _, err := repo.GetByIDs(canceled, []int64{1}); return err },
		"codes":    func() error { _, err := repo.GetByCodes(canceled, []string{"CODE"}); return err },
		"fetcher":  func() error { _, err := repo.GetByFetcherID(canceled, fetcherID); return err },
		"fetchers": func() error { _, err := repo.GetByFetcherIDs(canceled, []int64{fetcherID}); return err },
		"symbol":   func() error { _, err := repo.GetBySymbolID(canceled, symbolID); return err },
		"symbols":  func() error { _, err := repo.GetBySymbolIDs(canceled, []int64{symbolID}); return err },
		"list":     func() error { _, err := repo.List(canceled, domain.Filter{Limit: 10}); return err },
		"create": func() error {
			_, err := repo.Create(canceled, fetcherID, symbolID, "CODE", extractorProfile())
			return err
		},
		"update": func() error { _, err := repo.Update(canceled, 1, extractorProfile()); return err },
		"patch":  func() error { _, err := repo.Patch(canceled, 1, domain.Changes{}); return err },
		"delete": func() error { _, err := repo.Delete(canceled, 1); return err },
	} {
		if err := read(); !errors.Is(err, context.Canceled) {
			t.Fatalf("%s lost cancellation: %v", name, err)
		}
		if pool.Stat().AcquiredConns() != 0 {
			t.Fatalf("%s retained a connection", name)
		}
	}
	created, err := repo.Create(ctx, fetcherID, symbolID, "BROKEN", extractorProfile())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE extractors SET fields = '"invalid fields"'::jsonb WHERE id = $1`, created.ID); err != nil {
		t.Fatal(err)
	}
	for _, read := range []func() error{
		func() error { _, err := repo.GetByID(ctx, created.ID); return err },
		func() error { _, err := repo.GetByIDs(ctx, []int64{created.ID}); return err },
		func() error { _, err := repo.List(ctx, domain.Filter{Limit: 10}); return err },
	} {
		var decoding *json.UnmarshalTypeError
		if err := read(); !errors.As(err, &decoding) {
			t.Fatalf("lost JSON decoding cause: %v", err)
		}
		if pool.Stat().AcquiredConns() != 0 {
			t.Fatal("decoding failure retained a connection")
		}
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE extractors RENAME COLUMN title TO unavailable_title"); err != nil {
		t.Fatal(err)
	}
	for _, read := range []func() error{
		func() error { _, err := repo.GetByID(ctx, created.ID); return err },
		func() error { _, err := repo.GetByIDs(ctx, []int64{created.ID}); return err },
		func() error { _, err := repo.List(ctx, domain.Filter{Limit: 10}); return err },
	} {
		var native *pgconn.PgError
		if err := read(); !errors.As(err, &native) || native.Code != "42703" {
			t.Fatalf("lost native cause: %v", err)
		}
		if pool.Stat().AcquiredConns() != 0 {
			t.Fatal("SQL failure retained a connection")
		}
	}
}
