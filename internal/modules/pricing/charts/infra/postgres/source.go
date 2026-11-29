package postgres

import (
	"context"
	_ "embed"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
)

//go:embed queries/save_sources.sql
var saveSourcesSQL string

//go:embed queries/get_sources.sql
var getSourcesSQL string

//go:embed queries/range_source.sql
var rangeSourcesSQL string

//go:embed queries/save_source.sql
var saveSourceSQL string

func (r Repository) SaveSource(ctx context.Context, value domain.SourceCandle) error {
	_, err := r.DB.Exec(ctx, saveSourceSQL, value.ProviderID, value.SymbolID, value.IntervalSeconds, value.Timestamp, value.Open, value.High, value.Low, value.Close, value.FirstSampleAt, value.LastSampleAt)
	return err
}

func (r Repository) SaveSources(ctx context.Context, values []domain.SourceCandle) error {
	if len(values) == 0 {
		return nil
	}
	providerIDs := make([]int64, len(values))
	symbolIDs := make([]int64, len(values))
	intervals := make([]int64, len(values))
	timestamps := make([]int64, len(values))
	opens := make([]int64, len(values))
	highs := make([]int64, len(values))
	lows := make([]int64, len(values))
	closes := make([]int64, len(values))
	firstSamples := make([]int64, len(values))
	lastSamples := make([]int64, len(values))
	for i, value := range values {
		providerIDs[i] = value.ProviderID
		symbolIDs[i] = value.SymbolID
		intervals[i] = value.IntervalSeconds
		timestamps[i] = value.Timestamp
		opens[i] = value.Open
		highs[i] = value.High
		lows[i] = value.Low
		closes[i] = value.Close
		firstSamples[i] = value.FirstSampleAt
		lastSamples[i] = value.LastSampleAt
	}
	_, err := r.DB.Exec(ctx, saveSourcesSQL, providerIDs, symbolIDs, intervals, timestamps, opens, highs, lows, closes, firstSamples, lastSamples)
	return err
}

func (r Repository) GetSources(ctx context.Context, keys []domain.SourceKey) (map[domain.SourceKey]domain.Candle, error) {
	result := make(map[domain.SourceKey]domain.Candle, len(keys))
	if len(keys) == 0 {
		return result, nil
	}
	var providerIDs []int64
	var symbolIDs []int64
	var intervals []int64
	var timestamps []int64
	for _, value := range keys {
		providerIDs = append(providerIDs, value.ProviderID)
		symbolIDs = append(symbolIDs, value.SymbolID)
		intervals = append(intervals, value.IntervalSeconds)
		timestamps = append(timestamps, value.Timestamp)
	}
	rows, err := r.DB.Query(ctx, getSourcesSQL, providerIDs, symbolIDs, intervals, timestamps)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var value domain.SourceCandle
		if err := rows.Scan(&value.ProviderID, &value.SymbolID, &value.IntervalSeconds, &value.Timestamp, &value.Open, &value.High, &value.Low, &value.Close, &value.FirstSampleAt, &value.LastSampleAt); err != nil {
			return nil, err
		}
		result[domain.SourceKey{ProviderID: value.ProviderID, SymbolID: value.SymbolID, IntervalSeconds: value.IntervalSeconds, Timestamp: value.Timestamp}] = value.Candle
	}
	return result, rows.Err()
}

func (r Repository) GetSourceRange(ctx context.Context, providerID int64, symbolID int64, intervalSeconds, from, to int64) ([]domain.Candle, error) {
	rows, err := r.DB.Query(ctx, rangeSourcesSQL, providerID, symbolID, intervalSeconds, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Candle, error) {
		var value domain.Candle
		err := row.Scan(&value.IntervalSeconds, &value.Timestamp, &value.Open, &value.High, &value.Low, &value.Close, &value.FirstSampleAt, &value.LastSampleAt)
		return value, err
	})
}
