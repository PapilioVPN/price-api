// Package commands owns candle persistence after temporary observation capture.
package commands

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/calculation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
)

type Pending interface {
	GetPending(context.Context, int64, int64) ([]domain.Observation, error)
	Remove(context.Context, []domain.Observation) error
}

type Candles interface {
	GetAssets(context.Context, []domain.AssetKey) (map[domain.AssetKey]domain.Candle, error)
	GetSources(context.Context, []domain.SourceKey) (map[domain.SourceKey]domain.Candle, error)
	SaveAssets(context.Context, []domain.AssetCandle) error
	SaveSources(context.Context, []domain.SourceCandle) error
}

// Flush serializes this process's flush attempts while observations keep arriving.
// It materializes Redis, releases it, merges existing SQL candles in Go, persists
// native sets, then acknowledges only those observations. Failed writes retain
// the complete pending set for a later native task attempt.
type Flush struct {
	Pending   Pending
	Candles   Candles
	Interval  time.Duration
	BatchSize int64
	mu        sync.Mutex
}

type Result struct {
	Observations  int `json:"observations"`
	AssetCandles  int `json:"asset_candles"`
	SourceCandles int `json:"source_candles"`
}

func (f *Flush) Run(ctx context.Context, at time.Time) (Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var result Result
	if err := ctx.Err(); err != nil {
		return result, err
	}
	width := f.Interval.Milliseconds()
	before := at.UnixMilli() / width * width
	values, err := f.Pending.GetPending(ctx, before, f.BatchSize)
	if err != nil {
		return result, err
	}
	// Ordering also makes observations with the same millisecond deterministic.
	sort.Slice(values, func(i, j int) bool {
		if values[i].Timestamp == values[j].Timestamp {
			return values[i].ID < values[j].ID
		}
		return values[i].Timestamp < values[j].Timestamp
	})
	assets := make(map[domain.AssetKey]domain.Candle)
	sources := make(map[domain.SourceKey]domain.Candle)
	var included []domain.Observation
	interval := int64(f.Interval / time.Second)
	for _, value := range values {
		candle := calculation.FromObservation(value, interval)
		if candle.Timestamp+f.Interval.Milliseconds() > at.UnixMilli() {
			continue
		}
		included = append(included, value)
		if value.AssetID > 0 {
			key := domain.AssetKey{AssetID: value.AssetID, IntervalSeconds: interval, Timestamp: candle.Timestamp}
			if previous, ok := assets[key]; ok {
				candle = calculation.Merge(previous, candle)
			}
			assets[key] = candle
		} else {
			key := domain.SourceKey{ProviderID: value.ProviderID, SymbolID: value.SymbolID, IntervalSeconds: interval, Timestamp: candle.Timestamp}
			if previous, ok := sources[key]; ok {
				candle = calculation.Merge(previous, candle)
			}
			sources[key] = candle
		}
	}
	assetKeys := make([]domain.AssetKey, 0, len(assets))
	for key := range assets {
		assetKeys = append(assetKeys, key)
	}
	sourceKeys := make([]domain.SourceKey, 0, len(sources))
	for key := range sources {
		sourceKeys = append(sourceKeys, key)
	}
	oldAssets, err := f.Candles.GetAssets(ctx, assetKeys)
	if err != nil {
		return result, err
	}
	oldSources, err := f.Candles.GetSources(ctx, sourceKeys)
	if err != nil {
		return result, err
	}
	assetValues := make([]domain.AssetCandle, 0, len(assets))
	for key, candle := range assets {
		if old, ok := oldAssets[key]; ok {
			candle = calculation.Merge(old, candle)
		}
		assetValues = append(assetValues, domain.AssetCandle{AssetID: key.AssetID, Candle: candle})
	}
	sourceValues := make([]domain.SourceCandle, 0, len(sources))
	for key, candle := range sources {
		if old, ok := oldSources[key]; ok {
			candle = calculation.Merge(old, candle)
		}
		sourceValues = append(sourceValues, domain.SourceCandle{ProviderID: key.ProviderID, SymbolID: key.SymbolID, Candle: candle})
	}
	if err := f.Candles.SaveAssets(ctx, assetValues); err != nil {
		return result, err
	}
	if err := f.Candles.SaveSources(ctx, sourceValues); err != nil {
		return result, err
	}
	result = Result{Observations: len(included), AssetCandles: len(assetValues), SourceCandles: len(sourceValues)}
	if err := f.Pending.Remove(ctx, included); err != nil {
		return result, err
	}
	return result, nil
}
