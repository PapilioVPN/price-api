//go:build integration

package postgres_test

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

func TestConfigurationCollectionsUseTwoQueries(t *testing.T) {
	f := configurationFixture(t)
	rows, err := f.pool.Query(f.ctx, `INSERT INTO fetchers (provider_id, title, code, request, poll_interval_ns)
 SELECT $1, 'Request ' || n, 'REQUEST_' || n, $2, 5000000000
 FROM generate_series(1,125) AS n RETURNING id`, f.providerID, f.request)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO extractors (fetcher_id, symbol_id, title, code, format, fields)
 SELECT id, $2, 'Mapping ' || n, 'MAPPING_' || id || '_' || n, 'json', $3::jsonb
 FROM unnest($1::bigint[]) AS id CROSS JOIN generate_series(1,2) AS n`, ids, f.symbolID, f.fields); err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 10, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			requested := append(append([]int64{}, ids[:size]...), ids[0], -1)
			f.counter.Count.Store(0)
			items, err := f.repository.GetByFetcherIDs(f.ctx, requested)
			if err != nil || len(items) != size {
				t.Fatalf("set: count=%d want=%d error=%v", len(items), size, err)
			}
			f.queries(t, 2)
			for i, item := range items {
				if item.ID != ids[i] || item.ProviderID != f.providerID || len(item.Extractors) != 2 ||
					!reflect.DeepEqual(item.Request, f.request) || item.Credentials["token"] != "test-token" {
					t.Fatalf("set lost membership/order/request: position=%d", i)
				}
				for j, mapping := range item.Extractors {
					if mapping.FetcherID != item.ID || mapping.Code != fmt.Sprintf("MAPPING_%d_%d", item.ID, j+1) ||
						mapping.SymbolCode != "Gold/%" || !reflect.DeepEqual(mapping.Fields, f.fields) {
						t.Fatalf("mapping assigned to wrong parent or changed fields: fetcher=%d", item.ID)
					}
				}
			}
		})
	}
	for _, read := range []func() ([]domain.FetcherConfiguration, error){
		func() ([]domain.FetcherConfiguration, error) { return f.repository.GetActive(f.ctx) },
		func() ([]domain.FetcherConfiguration, error) {
			return f.repository.GetByProviderID(f.ctx, f.providerID)
		},
	} {
		f.counter.Count.Store(0)
		items, err := read()
		if err != nil || len(items) != 126 || items[0].ID != f.fetcherID || len(items[125].Extractors) != 2 {
			t.Fatalf("complete read was truncated or lost mappings: count=%d error=%v", len(items), err)
		}
		f.queries(t, 2)
	}
	// One request may produce more mappings than a public list page permits.
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO extractors (fetcher_id, symbol_id, title, code, format, fields)
 SELECT $1, $2, 'Mapping ' || n, 'EXTRA_' || n, 'json', $3::jsonb
 FROM generate_series(1,125) AS n`, f.fetcherID, f.symbolID, f.fields); err != nil {
		t.Fatal(err)
	}
	f.counter.Count.Store(0)
	single, err := f.repository.GetByFetcherID(f.ctx, f.fetcherID)
	if err != nil || single == nil || len(single.Extractors) != 126 {
		t.Fatalf("single aggregate lost mappings: found=%v error=%v", single != nil, err)
	}
	f.queries(t, 2)
}

func TestConfigurationIsolationAndEmptyReads(t *testing.T) {
	f := configurationFixture(t)
	var otherProviderID, otherFetcherID int64
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO providers (group_id, title, code, credentials)
 VALUES ($1, 'Other provider', 'OTHER', '{"token":"other"}') RETURNING id`, f.groupID).Scan(&otherProviderID); err != nil {
		t.Fatal(err)
	}
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO fetchers (provider_id, title, code, request, poll_interval_ns)
 VALUES ($1, 'Other request', 'OTHER', $2, 5000000000) RETURNING id`, otherProviderID, f.request).Scan(&otherFetcherID); err != nil {
		t.Fatal(err)
	}
	f.counter.Count.Store(0)
	items, err := f.repository.GetByProviderID(f.ctx, otherProviderID)
	if err != nil || len(items) != 1 || items[0].ID != otherFetcherID || items[0].Credentials["token"] != "other" ||
		items[0].Extractors == nil || len(items[0].Extractors) != 0 {
		t.Fatalf("provider isolation/empty aggregate: count=%d error=%v", len(items), err)
	}
	f.queries(t, 2)
	f.counter.Count.Store(0)
	if items, err := f.repository.GetByFetcherIDs(f.ctx, nil); err != nil || items == nil || len(items) != 0 {
		t.Fatalf("empty set: count=%d error=%v", len(items), err)
	}
	f.queries(t, 0)
	for _, read := range []func() ([]domain.FetcherConfiguration, error){
		func() ([]domain.FetcherConfiguration, error) { return f.repository.GetByFetcherIDs(f.ctx, []int64{-1}) },
		func() ([]domain.FetcherConfiguration, error) { return f.repository.GetByProviderID(f.ctx, -1) },
	} {
		f.counter.Count.Store(0)
		items, err := read()
		if err != nil || items == nil || len(items) != 0 {
			t.Fatalf("missing collection: count=%d error=%v", len(items), err)
		}
		f.queries(t, 1)
	}
	f.counter.Count.Store(0)
	if item, err := f.repository.GetByFetcherID(f.ctx, -1); err != nil || item != nil {
		t.Fatalf("missing single: found=%v error=%v", item != nil, err)
	}
	f.queries(t, 1)
	if _, err := f.pool.Exec(f.ctx, "UPDATE fetchers SET is_active=false"); err != nil {
		t.Fatal(err)
	}
	f.counter.Count.Store(0)
	if items, err := f.repository.GetActive(f.ctx); err != nil || items == nil || len(items) != 0 {
		t.Fatalf("no active fetchers: count=%d error=%v", len(items), err)
	}
	f.queries(t, 1)
}
