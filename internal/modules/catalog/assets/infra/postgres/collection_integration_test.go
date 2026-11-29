//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/domain"
)

func TestCollectionQueryCountsStayConstant(t *testing.T) {
	ctx, pool, repo, counter := repositoryFixture(t)
	rows, err := pool.Query(ctx, `INSERT INTO assets (title, code, is_active, priority)
		SELECT 'Asset ' || n, 'CODE_' || n, n % 2 = 0, n
		FROM generate_series(1, 100) AS n RETURNING id`)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 10, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			counter.Count.Store(0)
			byID, err := repo.GetByIDs(ctx, append(append([]int64{}, ids[:size]...), ids[0], 0))
			if err != nil || len(byID) != size {
				t.Fatalf("set read must deduplicate and omit misses: count=%d error=%v", len(byID), err)
			}
			assertQueryCount(t, pool, counter, 1)
			codes := make([]string, size, size+2)
			for i := range codes {
				codes[i] = fmt.Sprintf("CODE_%d", i+1)
			}
			counter.Count.Store(0)
			byCode, err := repo.GetByCodes(ctx, append(codes, codes[0], "missing"))
			if err != nil || len(byCode) != size {
				t.Fatalf("code set read: count=%d error=%v", len(byCode), err)
			}
			assertQueryCount(t, pool, counter, 1)
			counter.Count.Store(0)
			page, err := repo.List(ctx, domain.Filter{Limit: size})
			if err != nil || len(page.Items) != size || page.Total != 100 {
				t.Fatalf("page size=%d total=%d error=%v", len(page.Items), page.Total, err)
			}
			assertQueryCount(t, pool, counter, 2)
		})
	}
	counter.Count.Store(0)
	emptyIDs, err := repo.GetByIDs(ctx, nil)
	if err != nil || emptyIDs == nil || len(emptyIDs) != 0 {
		t.Fatalf("empty ID set: %+v, %v", emptyIDs, err)
	}
	emptyCodes, err := repo.GetByCodes(ctx, []string{})
	if err != nil || emptyCodes == nil || len(emptyCodes) != 0 {
		t.Fatalf("empty code set: %+v, %v", emptyCodes, err)
	}
	assertQueryCount(t, pool, counter, 0)
	byCode, err := repo.GetByCodes(ctx, []string{"code_1"})
	if err != nil || len(byCode) != 0 {
		t.Fatalf("code set must be case-sensitive: %+v, %v", byCode, err)
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if _, err := repo.GetByIDs(canceled, ids); !errors.Is(err, context.Canceled) {
		t.Fatalf("set read lost cancellation: %v", err)
	}
	if _, err := repo.GetByID(canceled, ids[0]); !errors.Is(err, context.Canceled) {
		t.Fatalf("single read lost cancellation: %v", err)
	}
	if _, err := repo.List(canceled, domain.Filter{Limit: 10}); !errors.Is(err, context.Canceled) {
		t.Fatalf("list lost cancellation: %v", err)
	}
}

func TestAssetPagesPreserveFiltersOrderingAndEmptyTotals(t *testing.T) {
	ctx, pool, repo, counter := repositoryFixture(t)
	_, err := pool.Exec(ctx, `INSERT INTO assets (title, code, is_active, priority) VALUES
		('Gold 50%_\', 'GOLD_18', false, 1),
		('Silver', 'SILVER', true, 0),
		('gold', 'gold_18', true, 1),
		('Other', 'GOLD_24', true, 1)`)
	if err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	page, err := repo.List(ctx, domain.Filter{Limit: 10})
	if err != nil || page.Total != 4 || len(page.Items) != 4 {
		t.Fatalf("list all: %+v, %v", page, err)
	}
	for i, code := range []string{"SILVER", "GOLD_18", "gold_18", "GOLD_24"} {
		if page.Items[i].Code != code {
			t.Fatalf("priority/ID order: %+v", page.Items)
		}
	}
	assertQueryCount(t, pool, counter, 2)
	query, active := "GoLd", false
	page, err = repo.List(ctx, domain.Filter{Limit: 10, Query: &query, IsActive: &active})
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].Code != "GOLD_18" {
		t.Fatalf("case-insensitive search and inactive filter: %+v, %v", page, err)
	}
	page, err = repo.List(ctx, domain.Filter{Limit: 10, Offset: 100, Query: &query, IsActive: &active})
	if err != nil || page.Total != 1 || page.Items == nil || len(page.Items) != 0 {
		t.Fatalf("empty page lost filtered total: %+v, %v", page, err)
	}
	query = `%_\`
	page, err = repo.List(ctx, domain.Filter{Limit: 10, Query: &query})
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].Code != "GOLD_18" {
		t.Fatalf("search interpreted literal percent/underscore/backslash as wildcards: %+v, %v", page, err)
	}
	query = "x' OR true--"
	page, err = repo.List(ctx, domain.Filter{Limit: 10, Query: &query})
	if err != nil || page.Total != 0 || len(page.Items) != 0 {
		t.Fatalf("search was not parameterized: %+v, %v", page, err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("list retained a pooled connection")
	}
}
