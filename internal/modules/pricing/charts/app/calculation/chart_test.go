package calculation_test

import (
	"math"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/calculation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
)

func TestChartRollupAndWholeRangeMetadata(t *testing.T) {
	previous := int64(80)
	input := domain.Range{From: 300000, To: 1200000, IntervalSeconds: 300}
	values := []domain.Candle{
		{Timestamp: 300000, IntervalSeconds: 60, Open: 100, High: 150, Low: 90, Close: 110, FirstSampleAt: 300010, LastSampleAt: 350000},
		{Timestamp: 360000, IntervalSeconds: 60, Open: 120, High: 140, Low: 85, Close: 130, FirstSampleAt: 360020, LastSampleAt: 400000},
		{Timestamp: 900000, IntervalSeconds: 60, Open: 90, High: 100, Low: 70, Close: 80, FirstSampleAt: 900030, LastSampleAt: 950000},
	}
	got := calculation.Chart(values, &previous, input, 1100000)
	if len(got.Candles) != 2 || got.Candles[0].Timestamp != 300000 || got.Candles[0].Open != 100 || got.Candles[0].Close != 130 || got.Candles[0].High != 150 || got.Candles[0].Low != 85 {
		t.Fatal("rollup lost OHLC or filled a missing bucket", got)
	}
	m := got.Metadata
	if m.PointCount != 2 || *m.Open != 100 || *m.Close != 80 || *m.High != 150 || *m.Low != 70 || *m.FirstSampleAt != 300010 || *m.LastSampleAt != 950000 || *m.ReferencePrice != 80 || *m.Change != 0 || *m.ChangeBPS != 0 || *m.IsLastCandleClosed {
		t.Fatal("incorrect full-range metadata", m)
	}
	got = calculation.Chart(values, nil, input, 1200000)
	if *got.Metadata.ReferencePrice != 100 || *got.Metadata.Change != -20 || *got.Metadata.ChangeBPS != -2000 || !*got.Metadata.IsLastCandleClosed {
		t.Fatal("fallback reference or finality", got.Metadata)
	}
	if values[0].IntervalSeconds != 60 {
		t.Fatal("mutated stored candles")
	}
}

func TestChartMetadataPrecisionAbsenceAndOverflow(t *testing.T) {
	input := domain.Range{From: 0, To: 60000, IntervalSeconds: 60}
	for _, tc := range []struct {
		name            string
		previous, close int64
		change          *int64
		bps             *int64
	}{
		{"beyond float precision", 9007199254740993, 9007199254740994, ptr(1), ptr(0)},
		{"zero reference", 0, 10, ptr(10), nil},
		{"negative close", 10, -5, ptr(-15), ptr(-15000)},
		{"change overflow", math.MinInt64, math.MaxInt64, nil, ptr(-20000)},
		{"basis points overflow", 1, math.MaxInt64, ptr(math.MaxInt64 - 1), nil},
		{"ties round even", 20000, 20001, ptr(1), ptr(0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := domain.Candle{Open: tc.close, High: tc.close, Low: tc.close, Close: tc.close, FirstSampleAt: 1, LastSampleAt: 2}
			got := calculation.Chart([]domain.Candle{c}, &tc.previous, input, 60000).Metadata
			if !equal(got.Change, tc.change) || !equal(got.ChangeBPS, tc.bps) || *got.Close != tc.close {
				t.Fatal("precision/absence lost", got.Change, got.ChangeBPS)
			}
		})
	}
	got := calculation.Chart(nil, nil, input, 60000)
	if got.Candles == nil || len(got.Candles) != 0 || got.Metadata.PointCount != 0 || got.Metadata.Open != nil || got.Metadata.Change != nil || got.Metadata.IsLastCandleClosed != nil {
		t.Fatal("empty history invented values", got)
	}
}
func ptr(n int64) *int64     { return &n }
func equal(a, b *int64) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

func TestMonthlyChartPreservesLeapDurationLiveSamplesAndMetadata(t *testing.T) {
	for _, year := range []int{2024, 2025} {
		feb := time.Date(year, 2, 1, 0, 0, 0, 0, time.UTC)
		march := feb.AddDate(0, 1, 0)
		price := int64(9007199254740993)
		first := feb.Add(24 * time.Hour).UnixMilli()
		last := march.Add(4 * 24 * time.Hour).UnixMilli()
		values := []domain.Candle{
			{Timestamp: first, IntervalSeconds: 60, Open: price, High: math.MaxInt64, Low: price - 10, Close: price + 1, FirstSampleAt: first + 1, LastSampleAt: first + 59000},
			{Timestamp: last, IntervalSeconds: 3600, Open: price + 2, High: price + 2, Low: price + 2, Close: price + 2, FirstSampleAt: last + 1, LastSampleAt: last + 59000},
		}
		pending := []domain.Observation{
			{Timestamp: last + 60000, Price: price + 5},
			{Timestamp: march.UnixMilli() + 1, Price: price - 1},
		}
		input := domain.Range{From: feb.UnixMilli(), To: last + 120000, IntervalMonths: 1}
		got := calculation.Chart(calculation.WithPending(values, pending, input), &price, input, input.To)
		if len(got.Candles) != 2 || got.Candles[0].Timestamp != feb.UnixMilli() ||
			got.Candles[0].IntervalSeconds != int64(march.Sub(feb)/time.Second) ||
			got.Candles[1].Timestamp != march.UnixMilli() || got.Candles[1].Open != price-1 || got.Candles[1].Close != price+5 {
			t.Fatal("monthly buckets or endpoints changed", year, got.Candles)
		}
		m := got.Metadata
		if m.IntervalSeconds != 0 || m.IntervalMonths != 1 || m.PointCount != 2 || *m.High != math.MaxInt64 || *m.Low != price-10 || *m.Change != 5 || *m.ChangeBPS != 0 || *m.IsLastCandleClosed {
			t.Fatal("calendar metadata or live finality lost", year, m)
		}
		closed := calculation.Chart(values[:1], nil, input, march.UnixMilli())
		if !*closed.Metadata.IsLastCandleClosed || values[0].Timestamp != first || values[0].IntervalSeconds != 60 {
			t.Fatal("month end finality or input immutability changed", year)
		}
	}
}
