package redis

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/redis/go-redis/v9"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	redisstore "github.com/PapilioVPN/price-api/internal/platform/redis"
)

// Updates uses native Pub/Sub for live broadcast across API instances. The
// client is process-owned; each socket's subscription is closed with that socket.
// EncodePrivate is supplied by the owning output adapter at composition.
type Updates struct {
	Client        *redis.Client
	Channel       string
	EncodePrivate func(domain.Result) ([]byte, error)
}

type frames struct{ public, private []byte }

func (u Updates) prepare(update domain.PriceUpdate) (frames, error) {
	var result frames
	if u.EncodePrivate == nil {
		return result, errors.New("private price encoder is required")
	}
	var err error
	result.private, err = u.EncodePrivate(update.Result)
	if err != nil {
		return result, err
	}
	if update.Public && update.Result.Amounts.Price != nil {
		result.public, err = json.Marshal(struct {
			Code  string `json:"code"`
			Price int64  `json:"price"`
		}{update.Result.AssetCode, *update.Result.Amounts.Price})
	}
	return result, err
}

func (u Updates) queue(ctx context.Context, pipe redis.Pipeliner, value frames) {
	pipe.Publish(ctx, u.Channel+":private", value.private)
	if value.public != nil {
		pipe.Publish(ctx, u.Channel+":public", value.public)
	}
}

func (u Updates) PublishUpdate(ctx context.Context, update domain.PriceUpdate) error {
	value, err := u.prepare(update)
	if err != nil {
		return err
	}
	return redisstore.Write(ctx, u.Client, func(pipe redis.Pipeliner) error {
		u.queue(ctx, pipe, value)
		return nil
	})
}

func (u Updates) PublishUpdates(ctx context.Context, updates []domain.PriceUpdate) error {
	if len(updates) == 0 {
		return nil
	}
	prepared := make([]frames, len(updates))
	for i, update := range updates {
		value, err := u.prepare(update)
		if err != nil {
			return err
		}
		prepared[i] = value
	}
	return redisstore.Write(ctx, u.Client, func(pipe redis.Pipeliner) error {
		for _, value := range prepared {
			u.queue(ctx, pipe, value)
		}
		return nil
	})
}
