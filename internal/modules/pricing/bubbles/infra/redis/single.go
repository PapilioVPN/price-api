package redis

import (
	"context"
	"errors"

	"github.com/redis/go-redis/v9"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	redisstore "github.com/PapilioVPN/price-api/internal/platform/redis"
)

// Save always replaces the latest attempt. Only success replaces the final
// bubble price; both hashes have no TTL or timestamp arbitration.
func (r Repository) Save(ctx context.Context, value domain.Result) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	encoded, err := encode(value)
	if err != nil {
		return err
	}
	return redisstore.Write(ctx, r.Client, func(pipe redis.Pipeliner) error {
		pipe.HSet(ctx, runsKey, value.BubbleCode, encoded)
		if value.Status == domain.StatusSuccess {
			pipe.HSet(ctx, pricesKey, value.BubbleCode, encoded)
		}
		return nil
	})
}

func (r Repository) GetPrice(ctx context.Context, code string) (*domain.Result, error) {
	encoded, err := r.Client.HGet(ctx, pricesKey, code).Result()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return decode(code, encoded)
}

func (r Repository) GetLatestRun(ctx context.Context, code string) (*domain.Result, error) {
	encoded, err := r.Client.HGet(ctx, runsKey, code).Result()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return decode(code, encoded)
}
