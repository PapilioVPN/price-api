package redis

import (
	"context"
	"fmt"
	"sort"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
)

// Each series has a native set of pending IDs. Reads never scan unrelated
// observations; current and historical requests share the same index.
func (b *Buffer) GetAssetPending(ctx context.Context, id int64, input domain.Range) ([]domain.Observation, error) {
	return b.readSeries(ctx, fmt.Sprintf("a:%d", id), input, id, 0, 0)
}

func (b *Buffer) GetSourcePending(ctx context.Context, providerID, symbolID int64, input domain.Range) ([]domain.Observation, error) {
	return b.readSeries(ctx, fmt.Sprintf("s:%d:%d", providerID, symbolID), input, 0, providerID, symbolID)
}

func (b *Buffer) readSeries(ctx context.Context, pattern string, input domain.Range, assetID, providerID, symbolID int64) ([]domain.Observation, error) {
	ids, err := b.Client.SMembers(ctx, b.Key+":"+pattern).Result()
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []domain.Observation{}, nil
	}
	values, err := b.Client.HMGet(ctx, b.Key, ids...).Result()
	if err != nil {
		return nil, err
	}
	result := make([]domain.Observation, 0, len(values))
	for i, raw := range values {
		// A concurrent flush may have acknowledged this sample after SMEMBERS;
		// its committed SQL candle is read after this phase by the query owner.
		if raw == nil {
			continue
		}
		encoded, ok := raw.(string)
		if !ok {
			return nil, fmt.Errorf("invalid pending chart value")
		}
		value, err := decodeObservation(ids[i], encoded)
		if err != nil {
			return nil, err
		}
		if value.AssetID != assetID || value.ProviderID != providerID || value.SymbolID != symbolID {
			return nil, fmt.Errorf("mismatched chart observation series")
		}
		if value.Timestamp >= input.From && value.Timestamp < input.To {
			result = append(result, value)
		}
	}
	// Match the flush's ordering for samples with the same millisecond.
	sort.Slice(result, func(i, j int) bool {
		if result[i].Timestamp == result[j].Timestamp {
			return result[i].ID < result[j].ID
		}
		return result[i].Timestamp < result[j].Timestamp
	})
	return result, nil
}
