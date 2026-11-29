//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/calculation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestPreviousCloseUsesExactSeriesIntervalAndExclusiveTime(t *testing.T) {
	ctx, pool, count := testutil.Postgres(t)
	r := postgres.Repository{DB: pool}
	for i, v := range []struct{ asset, provider, symbol, interval, timestamp, price int64 }{
		{1, 1, 1, 60, 0, 9007199254740993},
		{1, 1, 1, 60, 60000, 9007199254740995},
		{1, 1, 1, 60, 120000, 999},
		{2, 2, 2, 60, 60000, 888},
		{1, 1, 1, 300, 0, 777},
	} {
		c := domain.Candle{Timestamp: v.timestamp, IntervalSeconds: v.interval, Open: v.price, High: v.price, Low: v.price, Close: v.price, FirstSampleAt: v.timestamp + 1, LastSampleAt: v.timestamp + 2}
		if err := r.SaveAsset(ctx, domain.AssetCandle{AssetID: v.asset, Candle: c}); err != nil {
			t.Fatal(i, err)
		}
		if err := r.SaveSource(ctx, domain.SourceCandle{ProviderID: v.provider, SymbolID: v.symbol, Candle: c}); err != nil {
			t.Fatal(i, err)
		}
	}
	for _, tc := range []struct {
		name string
		read func(context.Context) (*int64, error)
		want *int64
	}{
		{"asset previous", func(ctx context.Context) (*int64, error) { return r.GetAssetPreviousClose(ctx, 1, 60, 120000) }, number(9007199254740995)},
		{"source previous", func(ctx context.Context) (*int64, error) { return r.GetSourcePreviousClose(ctx, 1, 1, 60, 120000) }, number(9007199254740995)},
		{"other resolution", func(ctx context.Context) (*int64, error) { return r.GetAssetPreviousClose(ctx, 1, 300, 120000) }, number(777)},
		{"other asset", func(ctx context.Context) (*int64, error) { return r.GetAssetPreviousClose(ctx, 2, 60, 120000) }, number(888)},
		{"before first", func(ctx context.Context) (*int64, error) { return r.GetAssetPreviousClose(ctx, 1, 60, 0) }, nil},
		{"wrong source pair", func(ctx context.Context) (*int64, error) { return r.GetSourcePreviousClose(ctx, 1, 2, 60, 120000) }, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			count.Count.Store(0)
			got, err := tc.read(ctx)
			if err != nil || (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want || count.Count.Load() != 1 {
				t.Fatal("previous close", got, err, count.Count.Load())
			}
			cancelled, cancel := context.WithCancel(ctx)
			cancel()
			if _, err := tc.read(cancelled); !errors.Is(err, context.Canceled) {
				t.Fatal("native cancellation lost", err)
			}
			if pool.Stat().AcquiredConns() != 0 {
				t.Fatal("connection escaped read")
			}
		})
	}
}
func number(n int64) *int64 { return &n }

func TestChartCandlesMatchBaseRollupWithoutTransferringBaseRows(t *testing.T) {
	ctx, pool, count := testutil.Postgres(t)
	r := postgres.Repository{DB: pool}
	const base int64 = 1800000000000 / 86400000 * 86400000
	const price int64 = 9007199254740993
	input := domain.Range{From: base, To: base + 1500*60000}
	var candles []domain.Candle
	for i := int64(-1); i <= 1500; i++ {
		// Missing minutes and a whole missing five-minute bucket stay absent.
		if i%17 == 0 || i >= 20 && i < 30 {
			continue
		}
		timestamp := base + i*60000
		candles = append(candles, domain.Candle{Timestamp: timestamp, IntervalSeconds: 60,
			Open: price + i, High: price + i + 100, Low: price + i - 100, Close: price + i + 1,
			FirstSampleAt: timestamp + 1, LastSampleAt: timestamp + 59000})
	}
	var assets []domain.AssetCandle
	var sources []domain.SourceCandle
	for _, c := range candles {
		assets = append(assets, domain.AssetCandle{AssetID: 1, Candle: c})
		sources = append(sources, domain.SourceCandle{ProviderID: 1, SymbolID: 1, Candle: c})
	}
	// Insert out of order and include other identities/resolutions as decoys.
	slices.Reverse(assets)
	slices.Reverse(sources)
	decoy := domain.Candle{Timestamp: base, IntervalSeconds: 60, Open: 1, High: 1, Low: 1, Close: 1, FirstSampleAt: base + 1, LastSampleAt: base + 2}
	assets = append(assets, domain.AssetCandle{AssetID: 2, Candle: decoy})
	sources = append(sources, domain.SourceCandle{ProviderID: 2, SymbolID: 1, Candle: decoy}, domain.SourceCandle{ProviderID: 1, SymbolID: 2, Candle: decoy})
	decoy.IntervalSeconds = 300
	assets = append(assets, domain.AssetCandle{AssetID: 1, Candle: decoy})
	sources = append(sources, domain.SourceCandle{ProviderID: 1, SymbolID: 1, Candle: decoy})
	if err := r.SaveAssets(ctx, assets); err != nil {
		t.Fatal(err)
	}
	if err := r.SaveSources(ctx, sources); err != nil {
		t.Fatal(err)
	}
	var selected []domain.Candle
	for _, c := range candles {
		if c.Timestamp >= input.From && c.Timestamp < input.To {
			selected = append(selected, c)
		}
	}
	previous := price - 1
	for _, interval := range []int64{60, 300, 1800, 7200, 43200, 86400} {
		input.IntervalSeconds = interval
		want := calculation.Chart(selected, &previous, input, input.To)
		for _, tc := range []struct {
			name string
			read func(context.Context) ([]domain.Candle, error)
		}{
			{"asset", func(ctx context.Context) ([]domain.Candle, error) { return r.GetAssetChartCandles(ctx, 1, 60, input) }},
			{"source", func(ctx context.Context) ([]domain.Candle, error) {
				return r.GetSourceChartCandles(ctx, 1, 1, 60, input)
			}},
		} {
			t.Run(tc.name+"/"+fmt.Sprint(interval), func(t *testing.T) {
				count.Count.Store(0)
				got, err := tc.read(ctx)
				if err != nil || !slices.Equal(got, want.Candles) || count.Count.Load() != 1 {
					t.Fatalf("rollup mismatch: interval=%d rows=%d want=%d queries=%d err=%v", interval, len(got), len(want.Candles), count.Count.Load(), err)
				}
				if interval > 60 && len(got) >= len(selected) {
					t.Fatal("base candles escaped aggregation")
				}
				if !reflect.DeepEqual(calculation.Chart(got, &previous, input, input.To), want) {
					t.Fatal("whole-range metadata changed after SQL aggregation")
				}
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				if _, err := tc.read(cancelled); !errors.Is(err, context.Canceled) {
					t.Fatal("native cancellation lost", err)
				}
				if pool.Stat().AcquiredConns() != 0 {
					t.Fatal("chart retained a connection")
				}
			})
		}
	}
	if got, err := r.GetAssetChartCandles(ctx, 999, 60, input); err != nil || len(got) != 0 {
		t.Fatal("missing asset history invented data", got, err)
	}
	if got, err := r.GetSourceChartCandles(ctx, 2, 2, 60, input); err != nil || len(got) != 0 {
		t.Fatal("missing source history invented data", got, err)
	}
}
