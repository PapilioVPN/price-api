//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
)

func TestProviderCollectionQueryCounts(t *testing.T) {
	ctx, pool, repo, counter, _ := providerFixture(t)
	rows, err := pool.Query(ctx, `INSERT INTO source_groups (title, code)
		SELECT 'Group ' || n, 'GROUP_' || n FROM generate_series(1, 100) AS n RETURNING id`)
	if err != nil {
		t.Fatal(err)
	}
	groupIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	rows, err = pool.Query(ctx, `INSERT INTO providers (group_id, title, code, is_active)
		SELECT g.id, 'Provider ' || n, 'CODE_' || g.id || '_' || n, n = 1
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
			for name, read := range map[string]func() ([]domain.Provider, error){
				"IDs": func() ([]domain.Provider, error) { return repo.GetByIDs(ctx, append(ids, ids[0], -1)) },
				"codes": func() ([]domain.Provider, error) {
					return repo.GetByCodes(ctx, append(codes, codes[0], "missing"))
				},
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
				for _, provider := range got {
					if code, ok := want[provider.ID]; !ok || code != provider.Code {
						t.Fatalf("%s returned unexpected/duplicate provider: %+v", name, provider)
					}
					delete(want, provider.ID)
				}
				assertQueries(t, pool, counter, 1)
			}
			counter.Count.Store(0)
			got, err := repo.GetByGroupIDs(ctx, append(append([]int64{}, groupIDs[:size]...), groupIDs[0], -1))
			if err != nil || len(got) != size*2 {
				t.Fatalf("group set: count=%d error=%v", len(got), err)
			}
			membership := make(map[int64]int, size)
			for _, provider := range got {
				membership[provider.GroupID]++
			}
			for _, id := range groupIDs[:size] {
				if membership[id] != 2 {
					t.Fatalf("group %d lost its providers: %+v", id, membership)
				}
			}
			assertQueries(t, pool, counter, 1)
			counter.Count.Store(0)
			page, err := repo.List(ctx, domain.Filter{Limit: size})
			if err != nil || len(page.Items) != size || page.Total != 200 {
				t.Fatalf("page: count=%d total=%d error=%v", len(page.Items), page.Total, err)
			}
			if !slices.IsSortedFunc(page.Items, func(a, b domain.Provider) int {
				if a.ID < b.ID {
					return -1
				}
				if a.ID > b.ID {
					return 1
				}
				return 0
			}) {
				t.Fatalf("page lost ID order: %+v", page.Items)
			}
			assertQueries(t, pool, counter, 2)
		})
	}
	counter.Count.Store(0)
	for _, read := range []func() ([]domain.Provider, error){
		func() ([]domain.Provider, error) { return repo.GetByIDs(ctx, nil) },
		func() ([]domain.Provider, error) { return repo.GetByCodes(ctx, []string{}) },
		func() ([]domain.Provider, error) { return repo.GetByGroupIDs(ctx, nil) },
	} {
		if got, err := read(); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("empty set: %+v, %v", got, err)
		}
	}
	assertQueries(t, pool, counter, 0)
	for _, read := range []func() ([]domain.Provider, error){
		func() ([]domain.Provider, error) { return repo.GetByIDs(ctx, []int64{-1}) },
		func() ([]domain.Provider, error) {
			return repo.GetByCodes(ctx, []string{strings.ToLower(identities[0].Code)})
		},
		func() ([]domain.Provider, error) { return repo.GetByGroupIDs(ctx, []int64{-1}) },
	} {
		counter.Count.Store(0)
		if got, err := read(); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("nonempty set without matches: %+v, %v", got, err)
		}
		assertQueries(t, pool, counter, 1)
	}
}

func TestProviderFiltersAndGroupReads(t *testing.T) {
	ctx, pool, repo, counter, groupID := providerFixture(t)
	var otherGroupID int64
	if err := pool.QueryRow(ctx, "INSERT INTO source_groups (title, code) VALUES ('World', 'WORLD') RETURNING id").Scan(&otherGroupID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO providers (group_id, title, code, is_active) VALUES
		($1, $3, 'GOLD', false), ($2, 'Silver', 'SILVER', true),
		($1, 'Gold', 'gold', true), ($2, 'Other gold', 'GLOBAL_GOLD', true)`,
		groupID, otherGroupID, "Gold 50%_\\"); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	page, err := repo.List(ctx, domain.Filter{Limit: 2, Offset: 1})
	if err != nil || page.Total != 4 || len(page.Items) != 2 ||
		page.Items[0].Code != "SILVER" || page.Items[1].Code != "gold" {
		t.Fatalf("page ordering/bounds: %+v, %v", page, err)
	}
	assertQueries(t, pool, counter, 2)
	query, active := "GoLd", false
	page, err = repo.List(ctx, domain.Filter{Limit: 10, GroupID: &groupID, Query: &query, IsActive: &active})
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].Code != "GOLD" {
		t.Fatalf("combined group/search/inactive filters: %+v, %v", page, err)
	}
	page, err = repo.List(ctx, domain.Filter{Limit: 10, Offset: 100, GroupID: &groupID, Query: &query, IsActive: &active})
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
	got, err := repo.GetByGroupID(ctx, groupID)
	if err != nil || len(got) != 2 || got[0].Code != "GOLD" || got[1].Code != "gold" ||
		got[0].GroupID != groupID || got[1].GroupID != groupID || got[0].IsActive {
		t.Fatalf("group read lost membership/order/inactive state: %+v, %v", got, err)
	}
	assertQueries(t, pool, counter, 1)
	counter.Count.Store(0)
	if got, err := repo.GetByGroupID(ctx, -1); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("missing group: %+v, %v", got, err)
	}
	assertQueries(t, pool, counter, 1)
}

func TestProviderCancellationAndNativeReadFailure(t *testing.T) {
	ctx, pool, repo, _, groupID := providerFixture(t)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for name, read := range map[string]func() error{
		"ID":     func() error { _, err := repo.GetByID(canceled, 1); return err },
		"code":   func() error { _, err := repo.GetByCode(canceled, "CODE"); return err },
		"IDs":    func() error { _, err := repo.GetByIDs(canceled, []int64{1}); return err },
		"codes":  func() error { _, err := repo.GetByCodes(canceled, []string{"CODE"}); return err },
		"group":  func() error { _, err := repo.GetByGroupID(canceled, groupID); return err },
		"groups": func() error { _, err := repo.GetByGroupIDs(canceled, []int64{groupID}); return err },
		"list":   func() error { _, err := repo.List(canceled, domain.Filter{Limit: 10}); return err },
		"create": func() error {
			_, err := repo.Create(canceled, "CODE", domain.Profile{GroupID: groupID, Title: "Canceled"})
			return err
		},
		"update": func() error {
			_, err := repo.Update(canceled, 1, domain.Profile{GroupID: groupID, Title: "Canceled"})
			return err
		},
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
	if _, err := pool.Exec(ctx, "ALTER TABLE providers RENAME COLUMN title TO unavailable_title"); err != nil {
		t.Fatal(err)
	}
	for _, read := range []func() error{
		func() error { _, err := repo.GetByID(ctx, 1); return err },
		func() error { _, err := repo.GetByIDs(ctx, []int64{1}); return err },
		func() error { _, err := repo.List(ctx, domain.Filter{Limit: 10}); return err },
	} {
		var native *pgconn.PgError
		if err := read(); !errors.As(err, &native) || native.Code != "42703" {
			t.Fatalf("read lost native cause: %v", err)
		}
		if pool.Stat().AcquiredConns() != 0 {
			t.Fatal("failed read retained a connection")
		}
	}
}
