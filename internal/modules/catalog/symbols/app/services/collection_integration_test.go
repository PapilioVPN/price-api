//go:build integration

package services_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"

	symbolservice "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	symbolpg "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestSymbolCollectionServiceUsesNativeSetPaths(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	service := symbolservice.Collection{Repository: symbolpg.Repository{DB: pool}}
	rows, err := pool.Query(ctx, `INSERT INTO assets (title, code)
		SELECT 'Asset ' || n, 'ASSET_' || n FROM generate_series(1, 100) AS n RETURNING id`)
	if err != nil {
		t.Fatal(err)
	}
	assetIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	rows, err = pool.Query(ctx, `INSERT INTO symbols (asset_id, code, title, currency, is_active)
		SELECT a.id, a.code || '_' || n, 'Quote ' || n, 'rial', n = 1
		FROM assets a CROSS JOIN generate_series(1, 2) AS n
		WHERE a.id = ANY($1::bigint[]) RETURNING id`, assetIDs)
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
			byID, err := service.GetByIDs(ctx, ids[:size])
			if err != nil || len(byID) != size || counter.Count.Load() != 1 {
				t.Fatalf("ID set: count=%d queries=%d error=%v", len(byID), counter.Count.Load(), err)
			}
			codes := make([]string, size)
			for i := range codes {
				codes[i] = fmt.Sprintf("ASSET_%d_1", i+1)
			}
			counter.Count.Store(0)
			byCode, err := service.GetByCodes(ctx, codes)
			if err != nil || len(byCode) != size || counter.Count.Load() != 1 {
				t.Fatalf("code set: count=%d queries=%d error=%v", len(byCode), counter.Count.Load(), err)
			}
			counter.Count.Store(0)
			byAssets, err := service.GetByAssetIDs(ctx, assetIDs[:size])
			if err != nil || len(byAssets) != size*2 || counter.Count.Load() != 1 {
				t.Fatalf("asset set: count=%d queries=%d error=%v", len(byAssets), counter.Count.Load(), err)
			}
			counter.Count.Store(0)
			page, err := service.List(ctx, domain.ListInput{Page: 1, PerPage: size})
			if err != nil || len(page.Items) != size || page.Total != 200 || counter.Count.Load() != 2 {
				t.Fatalf("page: %+v queries=%d error=%v", page, counter.Count.Load(), err)
			}
			if pool.Stat().AcquiredConns() != 0 {
				t.Fatal("collection retained a pooled connection")
			}
		})
	}
	counter.Count.Store(0)
	byAsset, err := service.GetByAssetID(ctx, assetIDs[0])
	if err != nil || len(byAsset) != 2 || counter.Count.Load() != 1 {
		t.Fatalf("single-asset symbols: %+v queries=%d error=%v", byAsset, counter.Count.Load(), err)
	}
	for _, symbol := range byAsset {
		if symbol.AssetID != assetIDs[0] {
			t.Fatalf("single-asset read included another asset: %+v", symbol)
		}
	}
	active := false
	page, err := service.List(ctx, domain.ListInput{Page: 1, PerPage: 1, AssetID: &assetIDs[0], IsActive: &active})
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].IsActive {
		t.Fatalf("membership and inactivity filters lost: %+v, %v", page, err)
	}
	if symbols, err := service.GetByAssetID(ctx, assetIDs[len(assetIDs)-1]+1000); err != nil || len(symbols) != 0 {
		t.Fatalf("missing asset must contribute no symbols: %+v, %v", symbols, err)
	}
	counter.Count.Store(0)
	for _, read := range []func() ([]domain.Symbol, error){
		func() ([]domain.Symbol, error) { return service.GetByIDs(ctx, nil) },
		func() ([]domain.Symbol, error) { return service.GetByCodes(ctx, nil) },
		func() ([]domain.Symbol, error) { return service.GetByAssetIDs(ctx, nil) },
	} {
		if symbols, err := read(); err != nil || symbols == nil || len(symbols) != 0 {
			t.Fatalf("empty set: %+v, %v", symbols, err)
		}
	}
	if counter.Count.Load() != 0 {
		t.Fatal("empty sets performed I/O")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := service.GetByAssetIDs(canceled, assetIDs); !errors.Is(err, context.Canceled) {
		t.Fatalf("set read lost cancellation: %v", err)
	}
	if _, err := service.List(canceled, domain.ListInput{Page: 1, PerPage: 1}); !errors.Is(err, context.Canceled) {
		t.Fatalf("page read lost cancellation: %v", err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("canceled operation retained a pooled connection")
	}
}
