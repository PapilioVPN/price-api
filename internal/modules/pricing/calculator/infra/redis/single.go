package redis

import (
	"context"
	"errors"

	"github.com/redis/go-redis/v9"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	chartdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	chartredis "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/redis"
	redisstore "github.com/PapilioVPN/price-api/internal/platform/redis"
)

// Save always replaces the latest attempt. Only a successful calculation replaces
// assets:price, so temporary unavailability preserves the last successful price.
// Both hashes have no expiry, timestamp arbitration or read-before-write.
func (r Repository) Save(ctx context.Context, value domain.Result) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	encoded, err := encode(value)
	if err != nil {
		return err
	}
	var pending chartredis.Prepared
	if r.Candles != nil && value.Status == domain.StatusSuccess && value.Amounts.Price != nil {
		pending, err = chartredis.Prepare([]chartdomain.Observation{chartObservation(value)})
		if err != nil {
			return err
		}
	}
	return redisstore.Write(ctx, r.Client, func(pipe redis.Pipeliner) error {
		pipe.HSet(ctx, runsKey, value.AssetCode, encoded)
		if value.Status == domain.StatusSuccess {
			pipe.HSet(ctx, pricesKey, value.AssetCode, encoded)
		}
		if r.Candles != nil {
			r.Candles.Queue(ctx, pipe, pending)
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
