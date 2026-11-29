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

	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/domain"
)

func TestFetcherCollectionQueryCounts(t *testing.T) {
	ctx, pool, repo, counter, providerID := fetcherFixture(t)
	rows, err := pool.Query(ctx, `INSERT INTO providers (group_id, title, code)
		SELECT p.group_id, 'Provider ' || n, 'PROVIDER_' || n
		FROM providers p CROSS JOIN generate_series(1, 100) AS n WHERE p.id = $1 RETURNING id`, providerID)
	if err != nil {
		t.Fatal(err)
	}
	providerIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	profile := fetcherProfile()
	rows, err = pool.Query(ctx, `INSERT INTO fetchers (provider_id, title, code, is_active, request, poll_interval_ns)
		SELECT p.id, 'Fetcher ' || n, 'CODE_' || p.id || '_' || n, n = 1, $2::jsonb, $3
		FROM providers p CROSS JOIN generate_series(1, 2) AS n
		WHERE p.id = ANY($1::bigint[]) RETURNING id, code`, providerIDs, profile.Request, int64(profile.PollInterval))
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
			for name, read := range map[string]func() ([]domain.Fetcher, error){
				"IDs":   func() ([]domain.Fetcher, error) { return repo.GetByIDs(ctx, append(ids, ids[0], -1)) },
				"codes": func() ([]domain.Fetcher, error) { return repo.GetByCodes(ctx, append(codes, codes[0], "missing")) },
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
				for _, fetcher := range got {
					if code, ok := want[fetcher.ID]; !ok || code != fetcher.Code || !reflect.DeepEqual(fetcher.Request, profile.Request) || fetcher.PollInterval != profile.PollInterval {
						t.Fatalf("%s returned unexpected/duplicate/incomplete fetcher: %+v", name, fetcher)
					}
					delete(want, fetcher.ID)
				}
				assertQueries(t, pool, counter, 1)
			}
			counter.Count.Store(0)
			got, err := repo.GetByProviderIDs(ctx, append(append([]int64{}, providerIDs[:size]...), providerIDs[0], -1))
			if err != nil || len(got) != size*2 {
				t.Fatalf("provider set: count=%d error=%v", len(got), err)
			}
			membership := make(map[int64]int)
			for _, fetcher := range got {
				membership[fetcher.ProviderID]++
			}
			for _, id := range providerIDs[:size] {
				if membership[id] != 2 {
					t.Fatalf("provider %d lost its fetchers: %+v", id, membership)
				}
			}
			assertQueries(t, pool, counter, 1)
			counter.Count.Store(0)
			page, err := repo.List(ctx, domain.Filter{Limit: size})
			if err != nil || len(page.Items) != size || page.Total != 200 ||
				!slices.IsSortedFunc(page.Items, func(a, b domain.Fetcher) int { return cmp.Compare(a.ID, b.ID) }) {
				t.Fatalf("page bounds/order/total: %+v, %v", page, err)
			}
			assertQueries(t, pool, counter, 2)
		})
	}
	counter.Count.Store(0)
	for _, read := range []func() ([]domain.Fetcher, error){
		func() ([]domain.Fetcher, error) { return repo.GetByIDs(ctx, nil) },
		func() ([]domain.Fetcher, error) { return repo.GetByCodes(ctx, []string{}) },
		func() ([]domain.Fetcher, error) { return repo.GetByProviderIDs(ctx, nil) },
	} {
		if got, err := read(); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("empty set: %+v, %v", got, err)
		}
	}
	assertQueries(t, pool, counter, 0)
	for _, read := range []func() ([]domain.Fetcher, error){
		func() ([]domain.Fetcher, error) { return repo.GetByIDs(ctx, []int64{-1}) },
		func() ([]domain.Fetcher, error) {
			return repo.GetByCodes(ctx, []string{strings.ToLower(identities[0].Code)})
		},
		func() ([]domain.Fetcher, error) { return repo.GetByProviderIDs(ctx, []int64{-1}) },
	} {
		counter.Count.Store(0)
		if got, err := read(); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("set without matches: %+v, %v", got, err)
		}
		assertQueries(t, pool, counter, 1)
	}
}

func TestFetcherFiltersAndProviderReads(t *testing.T) {
	ctx, pool, repo, counter, providerID := fetcherFixture(t)
	var otherProviderID int64
	if err := pool.QueryRow(ctx, `INSERT INTO providers (group_id, title, code)
		SELECT group_id, 'Other provider', 'OTHER' FROM providers WHERE id = $1 RETURNING id`, providerID).Scan(&otherProviderID); err != nil {
		t.Fatal(err)
	}
	profile := fetcherProfile()
	if _, err := pool.Exec(ctx, `INSERT INTO fetchers (provider_id, title, code, is_active, request, poll_interval_ns) VALUES
		($1, $3, 'GOLD', false, $4, $5), ($2, 'Silver', 'SILVER', true, $4, $5),
		($1, 'Gold', 'gold', true, $4, $5), ($2, 'Other gold', 'GLOBAL_GOLD', true, $4, $5)`,
		providerID, otherProviderID, "Gold 50%_\\", profile.Request, int64(profile.PollInterval)); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	page, err := repo.List(ctx, domain.Filter{Limit: 2, Offset: 1})
	if err != nil || page.Total != 4 || len(page.Items) != 2 || page.Items[0].Code != "SILVER" || page.Items[1].Code != "gold" {
		t.Fatalf("page ordering/bounds: %+v, %v", page, err)
	}
	assertQueries(t, pool, counter, 2)
	query, active := "GoLd", false
	page, err = repo.List(ctx, domain.Filter{Limit: 10, ProviderID: &providerID, Query: &query, IsActive: &active})
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].Code != "GOLD" {
		t.Fatalf("combined filters: %+v, %v", page, err)
	}
	page, err = repo.List(ctx, domain.Filter{Limit: 10, Offset: 100, ProviderID: &providerID, Query: &query, IsActive: &active})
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
	got, err := repo.GetByProviderID(ctx, providerID)
	if err != nil || len(got) != 2 || got[0].Code != "GOLD" || got[1].Code != "gold" ||
		got[0].ProviderID != providerID || got[1].ProviderID != providerID || got[0].IsActive {
		t.Fatalf("provider read lost membership/order/inactive state: %+v, %v", got, err)
	}
	assertQueries(t, pool, counter, 1)
	counter.Count.Store(0)
	if got, err := repo.GetByProviderID(ctx, -1); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("missing provider: %+v, %v", got, err)
	}
	assertQueries(t, pool, counter, 1)
}

func TestFetcherCancellationAndReadFailures(t *testing.T) {
	ctx, pool, repo, _, providerID := fetcherFixture(t)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for name, read := range map[string]func() error{
		"ID":        func() error { _, err := repo.GetByID(canceled, 1); return err },
		"code":      func() error { _, err := repo.GetByCode(canceled, "CODE"); return err },
		"IDs":       func() error { _, err := repo.GetByIDs(canceled, []int64{1}); return err },
		"codes":     func() error { _, err := repo.GetByCodes(canceled, []string{"CODE"}); return err },
		"provider":  func() error { _, err := repo.GetByProviderID(canceled, providerID); return err },
		"providers": func() error { _, err := repo.GetByProviderIDs(canceled, []int64{providerID}); return err },
		"list":      func() error { _, err := repo.List(canceled, domain.Filter{Limit: 10}); return err },
		"create":    func() error { _, err := repo.Create(canceled, providerID, "CODE", fetcherProfile()); return err },
		"update":    func() error { _, err := repo.Update(canceled, 1, fetcherProfile()); return err },
		"patch":     func() error { _, err := repo.Patch(canceled, 1, domain.Changes{}); return err },
		"delete":    func() error { _, err := repo.Delete(canceled, 1); return err },
	} {
		if err := read(); !errors.Is(err, context.Canceled) {
			t.Fatalf("%s lost cancellation: %v", name, err)
		}
		if pool.Stat().AcquiredConns() != 0 {
			t.Fatalf("%s retained a connection", name)
		}
	}
	created, err := repo.Create(ctx, providerID, "BROKEN", fetcherProfile())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE fetchers SET request = '"invalid request"'::jsonb WHERE id = $1`, created.ID); err != nil {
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
	if _, err := pool.Exec(ctx, "ALTER TABLE fetchers RENAME COLUMN title TO unavailable_title"); err != nil {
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
