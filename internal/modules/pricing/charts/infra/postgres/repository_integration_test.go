//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestChartRepositoryNativeSetsAndScalarRange(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	r := postgres.Repository{DB: pool}
	c := domain.Candle{Timestamp: 1800000000000, IntervalSeconds: 60, Open: 9007199254740993, High: math.MaxInt64, Low: 0, Close: 9007199254740995, FirstSampleAt: 1800000000001, LastSampleAt: 1800000055000}
	for _, size := range []int{1, 10, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			assets := make([]domain.AssetCandle, size)
			sources := make([]domain.SourceCandle, size)
			assetKeys := make([]domain.AssetKey, size)
			sourceKeys := make([]domain.SourceKey, size)
			for i := range assets {
				id := int64(i + 1)
				assets[i] = domain.AssetCandle{AssetID: id, Candle: c}
				sources[i] = domain.SourceCandle{ProviderID: id, SymbolID: 1, Candle: c}
				assetKeys[i] = domain.AssetKey{AssetID: id, IntervalSeconds: 60, Timestamp: c.Timestamp}
				sourceKeys[i] = domain.SourceKey{ProviderID: id, SymbolID: 1, IntervalSeconds: 60, Timestamp: c.Timestamp}
			}
			counter.Count.Store(0)
			if err := r.SaveAssets(ctx, assets); err != nil {
				t.Fatal(err)
			}
			if counter.Count.Load() != 1 {
				t.Fatal("asset write N+1", counter.Count.Load())
			}
			counter.Count.Store(0)
			if err := r.SaveSources(ctx, sources); err != nil {
				t.Fatal(err)
			}
			if counter.Count.Load() != 1 {
				t.Fatal("source write N+1", counter.Count.Load())
			}
			counter.Count.Store(0)
			a, err := r.GetAssets(ctx, assetKeys)
			if err != nil || len(a) != size || counter.Count.Load() != 1 {
				t.Fatal("asset read N+1", len(a), counter.Count.Load(), err)
			}
			for _, v := range a {
				if v != c {
					t.Fatal("asset precision changed", v)
				}
			}
			counter.Count.Store(0)
			s, err := r.GetSources(ctx, sourceKeys)
			if err != nil || len(s) != size || counter.Count.Load() != 1 {
				t.Fatal("source read N+1", len(s), counter.Count.Load(), err)
			}
			for _, v := range s {
				if v != c {
					t.Fatal("source precision changed", v)
				}
			}
		})
	}
	if err := r.SaveAsset(ctx, domain.AssetCandle{AssetID: 1, Candle: c}); err != nil {
		t.Fatal(err)
	}
	if err := r.SaveSource(ctx, domain.SourceCandle{ProviderID: 1, SymbolID: 2, Candle: c}); err != nil {
		t.Fatal(err)
	}
	rows, err := r.GetAssetRange(ctx, 1, 60, c.Timestamp, c.Timestamp+60000)
	if err != nil || len(rows) != 1 || rows[0] != c {
		t.Fatal("scalar range", rows, err)
	}
	rows, err = r.GetSourceRange(ctx, 1, 2, 60, c.Timestamp, c.Timestamp+60000)
	if err != nil || len(rows) != 1 || rows[0] != c {
		t.Fatal("source range", rows, err)
	}
	rows, err = r.GetAssetRange(ctx, 1, 60, c.Timestamp-60000, c.Timestamp)
	if err != nil || len(rows) != 0 {
		t.Fatal("range endpoint is not exclusive", rows, err)
	}
	counter.Count.Store(0)
	if _, err := r.GetAssets(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := r.GetSources(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := r.SaveAssets(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := r.SaveSources(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if counter.Count.Load() != 0 {
		t.Fatal("empty set used storage")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := (postgres.Repository{DB: tx}).SaveAsset(ctx, domain.AssetCandle{AssetID: 999, Candle: c}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err = r.GetAssetRange(ctx, 999, 60, c.Timestamp, c.Timestamp+60000)
	if err != nil || len(rows) != 0 {
		t.Fatal("repository committed caller transaction", rows, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := r.SaveAsset(cancelled, domain.AssetCandle{AssetID: 1, Candle: c}); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost", err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("repository retained connection")
	}
}
