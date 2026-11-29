package redis

import (
	"context"
	"fmt"

	"github.com/redis/go-redis/v9"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	chartdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	chartredis "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/redis"
	redisstore "github.com/PapilioVPN/price-api/internal/platform/redis"
)

// SaveMany serializes the complete set before a single native transaction. It
// uses bulk HSET mappings and never repeats scalar writes. Duplicate asset codes
// are rejected before I/O rather than producing ambiguous final snapshots.
func (r Repository) SaveMany(ctx context.Context, values []domain.Result) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(values) == 0 {
		return nil
	}
	var samples []chartdomain.Observation
	runs, prices := make(map[string]string, len(values)), make(map[string]string, len(values))
	for _, value := range values {
		if _, exists := runs[value.AssetCode]; exists {
			return domain.ErrInvalidInput
		}
		encoded, err := encode(value)
		if err != nil {
			return err
		}
		runs[value.AssetCode] = string(encoded)
		if value.Status == domain.StatusSuccess {
			prices[value.AssetCode] = string(encoded)
			if r.Candles != nil && value.Amounts.Price != nil {
				samples = append(samples, chartObservation(value))
			}
		}
	}
	pending, err := chartredis.Prepare(samples)
	if err != nil {
		return err
	}
	return redisstore.Write(ctx, r.Client, func(pipe redis.Pipeliner) error {
		pipe.HSet(ctx, runsKey, runs)
		if len(prices) != 0 {
			pipe.HSet(ctx, pricesKey, prices)
		}
		if r.Candles != nil {
			r.Candles.Queue(ctx, pipe, pending)
		}
		return nil
	})
}

func (r Repository) GetPrices(ctx context.Context, codes []string) (map[string]domain.Result, error) {
	if len(codes) == 0 {
		return map[string]domain.Result{}, nil
	}
	values, err := r.Client.HMGet(ctx, pricesKey, codes...).Result()
	if err != nil {
		return nil, err
	}
	return decodeSet(codes, values)
}

func (r Repository) GetLatestRuns(ctx context.Context, codes []string) (map[string]domain.Result, error) {
	if len(codes) == 0 {
		return map[string]domain.Result{}, nil
	}
	values, err := r.Client.HMGet(ctx, runsKey, codes...).Result()
	if err != nil {
		return nil, err
	}
	return decodeSet(codes, values)
}

// GetAllPrices reads the complete final-price hash without calculating anything.
func (r Repository) GetAllPrices(ctx context.Context) (map[string]domain.Result, error) {
	values, err := r.Client.HGetAll(ctx, pricesKey).Result()
	if err != nil {
		return nil, err
	}
	result := make(map[string]domain.Result, len(values))
	for code, encoded := range values {
		value, err := decode(code, encoded)
		if err != nil {
			return nil, err
		}
		result[code] = *value
	}
	return result, nil
}

func decodeSet(codes []string, values []any) (map[string]domain.Result, error) {
	result := make(map[string]domain.Result, len(values))
	for i, raw := range values {
		if raw == nil {
			continue
		}
		encoded, ok := raw.(string)
		if !ok {
			return nil, fmt.Errorf("decode asset calculation: unexpected Redis value")
		}
		value, err := decode(codes[i], encoded)
		if err != nil {
			return nil, err
		}
		result[codes[i]] = *value
	}
	return result, nil
}

// GetAllLatestRuns reads attempts independently of the last successful prices.
func (r Repository) GetAllLatestRuns(ctx context.Context) (map[string]domain.Result, error) {
	values, err := r.Client.HGetAll(ctx, runsKey).Result()
	if err != nil {
		return nil, err
	}
	result := make(map[string]domain.Result, len(values))
	for code, encoded := range values {
		value, err := decode(code, encoded)
		if err != nil {
			return nil, err
		}
		result[code] = *value
	}
	return result, nil
}
