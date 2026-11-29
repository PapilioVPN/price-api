package redis

import (
	"context"

	"github.com/redis/go-redis/v9"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	redisstore "github.com/PapilioVPN/price-api/internal/platform/redis"
)

// SaveMany serializes the entire set before one MULTI/EXEC with bulk HSETs.
// A native execution error does not imply rollback of already submitted effects.
func (r Repository) SaveMany(ctx context.Context, values []domain.Result) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(values) == 0 {
		return nil
	}
	runs, prices := make(map[string]string, len(values)), make(map[string]string, len(values))
	for _, value := range values {
		if _, exists := runs[value.BubbleCode]; exists {
			return domain.ErrInvalidRun
		}
		encoded, err := encode(value)
		if err != nil {
			return err
		}
		runs[value.BubbleCode] = string(encoded)
		if value.Status == domain.StatusSuccess {
			prices[value.BubbleCode] = string(encoded)
		}
	}
	return redisstore.Write(ctx, r.Client, func(pipe redis.Pipeliner) error {
		pipe.HSet(ctx, runsKey, runs)
		if len(prices) != 0 {
			pipe.HSet(ctx, pricesKey, prices)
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
