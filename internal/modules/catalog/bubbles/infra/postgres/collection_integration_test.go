//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/domain"
)

func TestBubbleCollectionQueryCountsStayConstant(t *testing.T) {
	ctx, pool, repo, counter := repositoryFixture(t)
	rows, err := pool.Query(ctx, `INSERT INTO bubbles (title, code, priority)
		SELECT 'Bubble ' || n, 'CODE_' || n, n
		FROM generate_series(1, 100) AS n RETURNING id, code`)
	if err != nil {
		t.Fatal(err)
	}
	type identity struct {
		ID   int64
		Code string
	}
	identities, err := pgx.CollectRows(rows, pgx.RowToStructByName[identity])
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 10, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			ids, codes := make([]int64, size), make([]string, size)
			expected := make(map[int64]string, size)
			for i, item := range identities[:size] {
				ids[i], codes[i] = item.ID, item.Code
				expected[item.ID] = item.Code
			}
			counter.Count.Store(0)
			byID, err := repo.GetByIDs(ctx, append(ids, ids[0], 0))
			if err != nil || len(byID) != size {
				t.Fatalf("ID set did not omit duplicates/misses: count=%d error=%v", len(byID), err)
			}
			for _, bubble := range byID {
				if expected[bubble.ID] != bubble.Code {
					t.Fatalf("ID set returned an unrequested definition: %+v", bubble)
				}
			}
			assertQueryCount(t, pool, counter, 1)
			counter.Count.Store(0)
			byCode, err := repo.GetByCodes(ctx, append(codes, codes[0], "missing"))
			if err != nil || len(byCode) != size {
				t.Fatalf("code set did not omit duplicates/misses: count=%d error=%v", len(byCode), err)
			}
			for _, bubble := range byCode {
				if expected[bubble.ID] != bubble.Code {
					t.Fatalf("code set returned an unrequested definition: %+v", bubble)
				}
			}
			assertQueryCount(t, pool, counter, 1)
			counter.Count.Store(0)
			page, err := repo.List(ctx, domain.Filter{Limit: size})
			if err != nil || len(page.Items) != size || page.Total != 100 {
				t.Fatalf("page: count=%d total=%d error=%v", len(page.Items), page.Total, err)
			}
			assertQueryCount(t, pool, counter, 2)
		})
	}
	counter.Count.Store(0)
	emptyIDs, err := repo.GetByIDs(ctx, nil)
	if err != nil || emptyIDs == nil || len(emptyIDs) != 0 {
		t.Fatalf("empty ID input: %+v, %v", emptyIDs, err)
	}
	emptyCodes, err := repo.GetByCodes(ctx, []string{})
	if err != nil || emptyCodes == nil || len(emptyCodes) != 0 {
		t.Fatalf("empty code input: %+v, %v", emptyCodes, err)
	}
	assertQueryCount(t, pool, counter, 0)
	misses, err := repo.GetByCodes(ctx, []string{"code_1"})
	if err != nil || misses == nil || len(misses) != 0 {
		t.Fatalf("code set must match exact case: %+v, %v", misses, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := repo.GetByIDs(canceled, []int64{identities[0].ID}); !errors.Is(err, context.Canceled) {
		t.Fatalf("ID set lost cancellation: %v", err)
	}
	if _, err := repo.GetByCodes(canceled, []string{identities[0].Code}); !errors.Is(err, context.Canceled) {
		t.Fatalf("code set lost cancellation: %v", err)
	}
	if _, err := repo.List(canceled, domain.Filter{Limit: 10}); !errors.Is(err, context.Canceled) {
		t.Fatalf("page lost cancellation: %v", err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("canceled collection read retained a connection")
	}
}

func TestBubblePagesPreserveSearchActivityAndOrder(t *testing.T) {
	ctx, pool, repo, _ := repositoryFixture(t)
	if _, err := pool.Exec(ctx, `INSERT INTO bubbles (title, code, is_active, priority) VALUES
		('Gold 50%_\', 'GOLD_18', false, 1),
		('Silver', 'SILVER', true, 0),
		('gold', 'gold_18', true, 1),
		('Other', 'GOLD_24', true, 1)`); err != nil {
		t.Fatal(err)
	}
	page, err := repo.List(ctx, domain.Filter{Limit: 10})
	if err != nil || page.Total != 4 || len(page.Items) != 4 {
		t.Fatalf("unfiltered page: %+v, %v", page, err)
	}
	for i, code := range []string{"SILVER", "GOLD_18", "gold_18", "GOLD_24"} {
		if page.Items[i].Code != code {
			t.Fatalf("priority/ID order changed: %+v", page.Items)
		}
	}
	page, err = repo.List(ctx, domain.Filter{Limit: 1, Offset: 2})
	if err != nil || page.Total != 4 || len(page.Items) != 1 || page.Items[0].Code != "gold_18" {
		t.Fatalf("pagination lost ordering or total: %+v, %v", page, err)
	}
	query, active := "GoLd", false
	page, err = repo.List(ctx, domain.Filter{Limit: 10, Query: &query, IsActive: &active})
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].Code != "GOLD_18" {
		t.Fatalf("search/activity filter: %+v, %v", page, err)
	}
	page, err = repo.List(ctx, domain.Filter{Limit: 10, Offset: 100, Query: &query, IsActive: &active})
	if err != nil || page.Total != 1 || page.Items == nil || len(page.Items) != 0 {
		t.Fatalf("empty page lost its filtered total: %+v, %v", page, err)
	}
	query = `%_\`
	page, err = repo.List(ctx, domain.Filter{Limit: 10, Query: &query})
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].Code != "GOLD_18" {
		t.Fatalf("search treated literal characters as wildcards: %+v, %v", page, err)
	}
	query = "x' OR true--"
	page, err = repo.List(ctx, domain.Filter{Limit: 10, Query: &query})
	if err != nil || page.Total != 0 || len(page.Items) != 0 {
		t.Fatalf("search was not parameterized: %+v, %v", page, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("pagination retained a pooled connection")
	}
}
