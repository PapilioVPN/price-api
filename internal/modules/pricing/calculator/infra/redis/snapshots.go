package redis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/redis/go-redis/v9"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
)

// GetPriceSnapshot reads the same authoritative hash without allocating the
// nested decision/derivation trace. It neither writes nor calculates a price.
func (r Repository) GetPriceSnapshot(ctx context.Context, code string) (*domain.PriceSnapshot, error) {
	data, err := r.Client.HGet(ctx, pricesKey, code).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return decodeSnapshot(code, data)
}

func (r Repository) GetPriceSnapshots(ctx context.Context, codes []string) (map[string]domain.PriceSnapshot, error) {
	result := make(map[string]domain.PriceSnapshot, len(codes))
	if len(codes) == 0 {
		return result, nil
	}
	values, err := r.Client.HMGet(ctx, pricesKey, codes...).Result()
	if err != nil {
		return nil, err
	}
	for i, raw := range values {
		if raw == nil {
			continue
		}
		data, ok := raw.(string)
		if !ok {
			return nil, fmt.Errorf("decode asset snapshot: unexpected Redis value")
		}
		value, err := decodeSnapshot(codes[i], []byte(data))
		if err != nil {
			return nil, err
		}
		result[codes[i]] = *value
	}
	return result, nil
}

func decodeSnapshot(code string, data []byte) (*domain.PriceSnapshot, error) {
	var value domain.PriceSnapshot
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, fmt.Errorf("decode asset snapshot: %w", err)
	}
	if value.AssetCode != code {
		return nil, fmt.Errorf("decode asset snapshot: mismatched asset code")
	}
	return &value, nil
}
