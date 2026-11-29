package postgres

import (
	"context"
	_ "embed"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
)

//go:embed queries/save_assets.sql
var saveAssetsSQL string

//go:embed queries/get_assets.sql
var getAssetsSQL string

//go:embed queries/range_asset.sql
var rangeAssetsSQL string

//go:embed queries/save_asset.sql
var saveAssetSQL string

func (r Repository) SaveAsset(ctx context.Context, value domain.AssetCandle) error {
	_, err := r.DB.Exec(ctx, saveAssetSQL, value.AssetID, value.IntervalSeconds, value.Timestamp, value.Open, value.High, value.Low, value.Close, value.FirstSampleAt, value.LastSampleAt)
	return err
}

func (r Repository) SaveAssets(ctx context.Context, values []domain.AssetCandle) error {
	if len(values) == 0 {
		return nil
	}
	assetIDs := make([]int64, len(values))
	intervals := make([]int64, len(values))
	timestamps := make([]int64, len(values))
	opens := make([]int64, len(values))
	highs := make([]int64, len(values))
	lows := make([]int64, len(values))
	closes := make([]int64, len(values))
	firstSamples := make([]int64, len(values))
	lastSamples := make([]int64, len(values))
	for i, value := range values {
		assetIDs[i] = value.AssetID
		intervals[i] = value.IntervalSeconds
		timestamps[i] = value.Timestamp
		opens[i] = value.Open
		highs[i] = value.High
		lows[i] = value.Low
		closes[i] = value.Close
		firstSamples[i] = value.FirstSampleAt
		lastSamples[i] = value.LastSampleAt
	}
	_, err := r.DB.Exec(ctx, saveAssetsSQL, assetIDs, intervals, timestamps, opens, highs, lows, closes, firstSamples, lastSamples)
	return err
}

func (r Repository) GetAssets(ctx context.Context, keys []domain.AssetKey) (map[domain.AssetKey]domain.Candle, error) {
	result := make(map[domain.AssetKey]domain.Candle, len(keys))
	if len(keys) == 0 {
		return result, nil
	}
	var assetIDs []int64
	var intervals []int64
	var timestamps []int64
	for _, value := range keys {
		assetIDs = append(assetIDs, value.AssetID)
		intervals = append(intervals, value.IntervalSeconds)
		timestamps = append(timestamps, value.Timestamp)
	}
	rows, err := r.DB.Query(ctx, getAssetsSQL, assetIDs, intervals, timestamps)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var value domain.AssetCandle
		if err := rows.Scan(&value.AssetID, &value.IntervalSeconds, &value.Timestamp, &value.Open, &value.High, &value.Low, &value.Close, &value.FirstSampleAt, &value.LastSampleAt); err != nil {
			return nil, err
		}
		result[domain.AssetKey{AssetID: value.AssetID, IntervalSeconds: value.IntervalSeconds, Timestamp: value.Timestamp}] = value.Candle
	}
	return result, rows.Err()
}

func (r Repository) GetAssetRange(ctx context.Context, assetID int64, intervalSeconds, from, to int64) ([]domain.Candle, error) {
	rows, err := r.DB.Query(ctx, rangeAssetsSQL, assetID, intervalSeconds, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Candle, error) {
		var value domain.Candle
		err := row.Scan(&value.IntervalSeconds, &value.Timestamp, &value.Open, &value.High, &value.Low, &value.Close, &value.FirstSampleAt, &value.LastSampleAt)
		return value, err
	})
}
