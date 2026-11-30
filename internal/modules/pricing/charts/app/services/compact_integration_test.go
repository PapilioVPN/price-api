//go:build integration

package services_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestCompactionPreservesOHLCBoundariesAndCalendarMonths(t *testing.T) {
	ctx, pool, _ := testutil.Postgres(t)
	store := postgres.Repository{DB: pool}
	at := time.Date(2026, 11, 17, 10, 17, 0, 0, time.FixedZone("test", 3*3600+1800))
	cutoff := at.UTC().Add(-30 * 24 * time.Hour).Truncate(time.Hour)
	oldHour := cutoff.Add(-2 * time.Hour)
	var assets []domain.AssetCandle
	var sources []domain.SourceCandle
	add := func(at time.Time, price int64) {
		ts := at.UnixMilli()
		c := domain.Candle{Timestamp: ts, IntervalSeconds: 60, Open: price, High: price, Low: price, Close: price, FirstSampleAt: ts + 1, LastSampleAt: ts + 59000}
		assets = append(assets, domain.AssetCandle{AssetID: 1, Candle: c})
		sources = append(sources, domain.SourceCandle{ProviderID: 1, SymbolID: 2, Candle: c})
	}
	for i, price := range []int64{9007199254740993, math.MaxInt64, -9, 9007199254740995} {
		add(oldHour.Add(time.Duration(i)*time.Minute), price)
	}
	// Retain the complete boundary hour even when part is older than thirty days.
	add(cutoff, 70)
	add(at.UTC().Truncate(time.Minute).Add(-time.Minute), 80)
	monthBoundary := time.Date(2025, 11, 1, 0, 0, 0, 0, time.UTC)
	add(monthBoundary, 89)
	for _, year := range []int{2024, 2025} {
		add(time.Date(year, 2, 1, 0, 0, 0, 0, time.UTC), 100)
		add(time.Date(year, 3, 1, 0, 0, 0, 0, time.UTC).Add(-time.Minute), 200)
	}
	if err := store.SaveAssets(ctx, assets); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveSources(ctx, sources); err != nil {
		t.Fatal(err)
	}
	command := services.Compact{Store: store, BaseInterval: time.Minute, MinuteKeep: 30 * 24 * time.Hour, HourKeep: 365 * 24 * time.Hour, BatchSize: 2}
	for i := 0; i < 10; i++ {
		result, err := command.Run(ctx, at)
		if err != nil {
			t.Fatal(err)
		}
		if result.AssetHours.Rows > 2 || result.SourceHours.Rows > 2 || result.AssetMonths.Rows > 2 || result.SourceMonths.Rows > 2 {
			t.Fatal("unbounded compaction", result)
		}
		if result == (services.CompactionResult{}) {
			break
		}
		if i == 9 {
			t.Fatal("backlog did not drain")
		}
	}
	for _, read := range []struct {
		name string
		get  func(int64, int64, int64) ([]domain.Candle, error)
	}{
		{"asset", func(interval, from, to int64) ([]domain.Candle, error) {
			return store.GetAssetRange(ctx, 1, interval, from, to)
		}},
		{"source", func(interval, from, to int64) ([]domain.Candle, error) {
			return store.GetSourceRange(ctx, 1, 2, interval, from, to)
		}},
	} {
		t.Run(read.name, func(t *testing.T) {
			rows, err := read.get(60, 0, at.UnixMilli())
			if err != nil || len(rows) != 2 || rows[0].Timestamp != cutoff.UnixMilli() {
				t.Fatal("recent/boundary minutes lost", rows, err)
			}
			rows, err = read.get(3600, oldHour.UnixMilli(), cutoff.UnixMilli())
			if err != nil || len(rows) != 1 || rows[0].Open != 9007199254740993 || rows[0].High != math.MaxInt64 || rows[0].Low != -9 || rows[0].Close != 9007199254740995 {
				t.Fatal("hour changed OHLC/precision", rows, err)
			}
			for _, year := range []int{2024, 2025} {
				start := time.Date(year, 2, 1, 0, 0, 0, 0, time.UTC)
				end := start.AddDate(0, 1, 0)
				rows, err = read.get(int64(end.Sub(start)/time.Second), start.UnixMilli(), end.UnixMilli())
				if err != nil || len(rows) != 1 || rows[0].Timestamp != start.UnixMilli() || rows[0].Open != 100 || rows[0].Close != 200 {
					t.Fatal("calendar month or leap-year duration changed", year, rows, err)
				}
			}
			rows, err = read.get(3600, monthBoundary.UnixMilli(), monthBoundary.Add(time.Hour).UnixMilli())
			if err != nil || len(rows) != 1 || rows[0].Close != 89 {
				t.Fatal("partial retention month was compacted too early", rows, err)
			}
		})
	}
	previous, err := store.GetAssetPreviousClose(ctx, 1, 60, time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC).UnixMilli())
	if err != nil || previous == nil || *previous != 200 {
		t.Fatal("monthly reference close lost", previous, err)
	}
	// A late old observation passes through both tiers and merges with the archive.
	late := time.Date(2024, 2, 15, 12, 0, 0, 0, time.UTC)
	c := domain.Candle{Timestamp: late.UnixMilli(), IntervalSeconds: 60, Open: math.MaxInt64, High: math.MaxInt64, Low: math.MaxInt64, Close: math.MaxInt64, FirstSampleAt: late.UnixMilli() + 1, LastSampleAt: late.UnixMilli() + 2}
	if err := store.SaveAsset(ctx, domain.AssetCandle{AssetID: 1, Candle: c}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveSource(ctx, domain.SourceCandle{ProviderID: 1, SymbolID: 2, Candle: c}); err != nil {
		t.Fatal(err)
	}
	if _, err := command.Run(ctx, at); err != nil {
		t.Fatal(err)
	}
	for _, read := range []func() ([]domain.Candle, error){
		func() ([]domain.Candle, error) { return store.GetAssetRange(ctx, 1, 29*86400, 0, at.UnixMilli()) },
		func() ([]domain.Candle, error) { return store.GetSourceRange(ctx, 1, 2, 29*86400, 0, at.UnixMilli()) },
	} {
		rows, err := read()
		if err != nil || len(rows) != 1 || rows[0].Open != 100 || rows[0].Close != 200 || rows[0].High != math.MaxInt64 {
			t.Fatal("late sample replaced monthly endpoints/extremes", rows, err)
		}
	}
}

func TestCompactionNativeSetsAndMixedResolutionReads(t *testing.T) {
	ctx, pool, counter := testutil.Postgres(t)
	store := postgres.Repository{DB: pool}
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	old := now.Add(-40 * 24 * time.Hour).UnixMilli()
	recent := now.Add(-time.Hour).UnixMilli()
	for _, size := range []int{1, 10, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			var assets []domain.AssetCandle
			var sources []domain.SourceCandle
			for i := 1; i <= size; i++ {
				for _, ts := range []int64{old, old + 60000, recent} {
					c := domain.Candle{Timestamp: ts, IntervalSeconds: 60, Open: 9007199254740993, High: 9007199254740995, Low: 9007199254740991, Close: 9007199254740994, FirstSampleAt: ts + 1, LastSampleAt: ts + 59000}
					assets = append(assets, domain.AssetCandle{AssetID: int64(i), Candle: c})
					sources = append(sources, domain.SourceCandle{ProviderID: int64(i), SymbolID: 2, Candle: c})
				}
			}
			if err := store.SaveAssets(ctx, assets); err != nil {
				t.Fatal(err)
			}
			if err := store.SaveSources(ctx, sources); err != nil {
				t.Fatal(err)
			}
			input := domain.Range{From: old, To: now.UnixMilli(), IntervalSeconds: 86400}
			before, err := store.GetAssetChartCandles(ctx, 1, 60, input)
			if err != nil {
				t.Fatal(err)
			}
			beforeSource, err := store.GetSourceChartCandles(ctx, 1, 2, 60, input)
			if err != nil {
				t.Fatal(err)
			}
			command := services.Compact{Store: store, BaseInterval: time.Minute, MinuteKeep: 30 * 24 * time.Hour, HourKeep: 365 * 24 * time.Hour, BatchSize: 1000}
			counter.Count.Store(0)
			result, err := command.Run(ctx, now)
			if err != nil || result.AssetHours.Rows != int64(size*2) || result.SourceHours.Rows != int64(size*2) || counter.Count.Load() != 4 {
				t.Fatal("compaction N+1 or dropped rows", result, err, counter.Count.Load())
			}
			after, err := store.GetAssetChartCandles(ctx, 1, 60, input)
			if err != nil || !slices.Equal(before, after) {
				t.Fatal("mixed resolution changed chart", before, after, err)
			}
			after, err = store.GetSourceChartCandles(ctx, 1, 2, 60, input)
			if err != nil || !slices.Equal(beforeSource, after) {
				t.Fatal("mixed source chart changed", beforeSource, after, err)
			}
			previous, err := store.GetAssetPreviousClose(ctx, 1, 60, old+3600000)
			if err != nil || previous == nil || *previous != 9007199254740994 {
				t.Fatal("hourly previous close lost", previous, err)
			}
			if _, err := pool.Exec(ctx, "TRUNCATE asset_candles,source_candles"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCompactionFailureAndCallerRollbackKeepOriginalRows(t *testing.T) {
	ctx, pool, _ := testutil.Postgres(t)
	store := postgres.Repository{DB: pool}
	c := domain.Candle{Timestamp: 1800000000000, IntervalSeconds: 60, Open: 1, High: 3, Low: 0, Close: 2, FirstSampleAt: 1800000000001, LastSampleAt: 1800000059000}
	if err := store.SaveAsset(ctx, domain.AssetCandle{AssetID: 1, Candle: c}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveSource(ctx, domain.SourceCandle{ProviderID: 1, SymbolID: 2, Candle: c}); err != nil {
		t.Fatal(err)
	}
	input := domain.Compaction{SourceSeconds: 60, TargetSeconds: 3600, Before: c.Timestamp + 3600000, Limit: 10}
	for _, owner := range []string{"asset", "source"} {
		t.Run(owner, func(t *testing.T) {
			table := owner + "_candles"
			// Inject a real insert failure in this disposable schema only.
			if _, err := pool.Exec(ctx, "ALTER TABLE "+table+" ADD CONSTRAINT injected_failure CHECK(interval_seconds <> 3600)"); err != nil {
				t.Fatal(err)
			}
			var err error
			if owner == "asset" {
				_, err = store.CompactAssets(ctx, input)
			} else {
				_, err = store.CompactSources(ctx, input)
			}
			if err == nil {
				t.Fatal("replacement failure hidden")
			}
			var count int64
			if err := pool.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE interval_seconds=60").Scan(&count); err != nil || count != 1 {
				t.Fatal("failed replacement deleted originals", count, err)
			}
			if _, err := pool.Exec(ctx, "ALTER TABLE "+table+" DROP CONSTRAINT injected_failure"); err != nil {
				t.Fatal(err)
			}
		})
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	txStore := postgres.Repository{DB: tx}
	if _, err := txStore.CompactAssets(ctx, input); err != nil {
		t.Fatal(err)
	}
	if _, err := txStore.CompactSources(ctx, input); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := store.GetAssetRange(ctx, 1, 60, 0, input.Before)
	if err != nil || len(rows) != 1 || rows[0] != c {
		t.Fatal("caller rollback lost originals", rows, err)
	}
	rows, err = store.GetSourceRange(ctx, 1, 2, 60, 0, input.Before)
	if err != nil || len(rows) != 1 || rows[0] != c {
		t.Fatal("source rollback lost originals", rows, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := store.CompactAssets(cancelled, input); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation cause lost", err)
	}
	if _, err := store.CompactSources(cancelled, input); !errors.Is(err, context.Canceled) {
		t.Fatal("source cancellation cause lost", err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("compaction retained a connection")
	}
}
