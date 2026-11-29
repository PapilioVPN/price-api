//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
)

func TestSymbolCollectionQueryCountsStayConstant(t *testing.T) {
	ctx, pool, repo, counter, _ := repositoryFixture(t)
	rows, err := pool.Query(ctx, `INSERT INTO assets (title, code)
		SELECT 'Asset ' || n, 'ASSET_' || n FROM generate_series(1, 100) AS n RETURNING id`)
	if err != nil {
		t.Fatal(err)
	}
	assetIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	rows, err = pool.Query(ctx, `INSERT INTO symbols (asset_id, title, code, currency, is_active, priority)
		SELECT a.id, 'Quote ' || n, 'CODE_' || a.id || '_' || n, 'rial', n = 1, n
		FROM assets a CROSS JOIN generate_series(1, 2) AS n
		WHERE a.id = ANY($1::bigint[]) RETURNING id, code`, assetIDs)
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
			counter.Count.Store(0)
			byID, err := repo.GetByIDs(ctx, append(ids, ids[0], 0))
			if err != nil || len(byID) != size {
				t.Fatalf("ID set must omit duplicates and misses: count=%d error=%v", len(byID), err)
			}
			assertQueryCount(t, pool, counter, 1)
			counter.Count.Store(0)
			byCode, err := repo.GetByCodes(ctx, append(codes, codes[0], "missing"))
			if err != nil || len(byCode) != size {
				t.Fatalf("code set read: count=%d error=%v", len(byCode), err)
			}
			assertQueryCount(t, pool, counter, 1)
			counter.Count.Store(0)
			byAssets, err := repo.GetByAssetIDs(ctx, append(append([]int64{}, assetIDs[:size]...), assetIDs[0], 0))
			if err != nil || len(byAssets) != size*2 {
				t.Fatalf("asset set read: count=%d error=%v", len(byAssets), err)
			}
			membership := make(map[int64]int, size)
			for _, symbol := range byAssets {
				membership[symbol.AssetID]++
			}
			for _, id := range assetIDs[:size] {
				if membership[id] != 2 {
					t.Fatalf("asset %d lost its symbol association: %+v", id, membership)
				}
			}
			assertQueryCount(t, pool, counter, 1)
			counter.Count.Store(0)
			page, err := repo.List(ctx, domain.Filter{Limit: size})
			if err != nil || len(page.Items) != size || page.Total != 200 {
				t.Fatalf("page: size=%d total=%d error=%v", len(page.Items), page.Total, err)
			}
			assertQueryCount(t, pool, counter, 2)
		})
	}
	counter.Count.Store(0)
	for _, read := range []func() ([]domain.Symbol, error){
		func() ([]domain.Symbol, error) { return repo.GetByIDs(ctx, nil) },
		func() ([]domain.Symbol, error) { return repo.GetByCodes(ctx, []string{}) },
		func() ([]domain.Symbol, error) { return repo.GetByAssetIDs(ctx, nil) },
	} {
		if symbols, err := read(); err != nil || symbols == nil || len(symbols) != 0 {
			t.Fatalf("empty set must be a nonnil empty result: %+v, %v", symbols, err)
		}
	}
	assertQueryCount(t, pool, counter, 0)
	if symbols, err := repo.GetByCodes(ctx, []string{"code_2_1"}); err != nil || len(symbols) != 0 {
		t.Fatalf("code set must be case-sensitive: %+v, %v", symbols, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := repo.GetByID(canceled, identities[0].ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("single read lost cancellation: %v", err)
	}
	if _, err := repo.GetByIDs(canceled, []int64{identities[0].ID}); !errors.Is(err, context.Canceled) {
		t.Fatalf("set read lost cancellation: %v", err)
	}
	if _, err := repo.GetByAssetID(canceled, assetIDs[0]); !errors.Is(err, context.Canceled) {
		t.Fatalf("asset read lost cancellation: %v", err)
	}
	if _, err := repo.GetByAssetIDs(canceled, assetIDs); !errors.Is(err, context.Canceled) {
		t.Fatalf("asset set read lost cancellation: %v", err)
	}
	if _, err := repo.List(canceled, domain.Filter{Limit: 10}); !errors.Is(err, context.Canceled) {
		t.Fatalf("list lost cancellation: %v", err)
	}
	if _, err := repo.Create(canceled, assetIDs[0], "CANCELED", domain.Profile{Title: "Canceled", Currency: domain.CurrencyRial}); !errors.Is(err, context.Canceled) {
		t.Fatalf("write lost cancellation: %v", err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("canceled operation retained a pooled connection")
	}
}

func TestSymbolPagesAndAssetReads(t *testing.T) {
	ctx, pool, repo, counter, assetID := repositoryFixture(t)
	var otherAssetID int64
	if err := pool.QueryRow(ctx, "INSERT INTO assets (title, code) VALUES ('Silver', 'SILVER') RETURNING id").Scan(&otherAssetID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO symbols (asset_id, title, code, currency, is_active, priority) VALUES
		($1, $3, 'GOLD_18', 'rial', false, 1),
		($2, 'Silver', 'SILVER', 'rial', true, 0),
		($1, 'Gold', 'gold_18', 'rial', true, 1),
		($2, 'Other gold', 'GOLD_24', 'usd', true, 1)`, assetID, otherAssetID, `Gold 50%_\`); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	page, err := repo.List(ctx, domain.Filter{Limit: 10})
	if err != nil || page.Total != 4 || len(page.Items) != 4 {
		t.Fatalf("all symbols: %+v, %v", page, err)
	}
	for i, code := range []string{"SILVER", "GOLD_18", "gold_18", "GOLD_24"} {
		if page.Items[i].Code != code {
			t.Fatalf("priority/ID ordering: %+v", page.Items)
		}
	}
	assertQueryCount(t, pool, counter, 2)
	query, active := "GoLd", false
	page, err = repo.List(ctx, domain.Filter{Limit: 10, AssetID: &assetID, Query: &query, IsActive: &active})
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].Code != "GOLD_18" {
		t.Fatalf("combined membership/search/inactive filters: %+v, %v", page, err)
	}
	page, err = repo.List(ctx, domain.Filter{Limit: 10, Offset: 100, AssetID: &assetID, Query: &query, IsActive: &active})
	if err != nil || page.Total != 1 || page.Items == nil || len(page.Items) != 0 {
		t.Fatalf("empty page lost total: %+v, %v", page, err)
	}
	query = `%_\`
	page, err = repo.List(ctx, domain.Filter{Limit: 10, Query: &query})
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].Code != "GOLD_18" {
		t.Fatalf("search must treat percent/underscore/backslash literally: %+v, %v", page, err)
	}
	query = "x' OR true--"
	page, err = repo.List(ctx, domain.Filter{Limit: 10, Query: &query})
	if err != nil || page.Total != 0 || len(page.Items) != 0 {
		t.Fatalf("search must be parameterized: %+v, %v", page, err)
	}
	counter.Count.Store(0)
	symbols, err := repo.GetByAssetID(ctx, assetID)
	if err != nil || len(symbols) != 2 || symbols[0].Code != "GOLD_18" || symbols[1].Code != "gold_18" || symbols[0].IsActive {
		t.Fatalf("asset read must include only its symbols in priority/ID order, including inactive ones: %+v, %v", symbols, err)
	}
	assertQueryCount(t, pool, counter, 1)
	counter.Count.Store(0)
	if symbols, err := repo.GetByAssetID(ctx, -1); err != nil || symbols == nil || len(symbols) != 0 {
		t.Fatalf("missing asset: %+v, %v", symbols, err)
	}
	assertQueryCount(t, pool, counter, 1)
}
