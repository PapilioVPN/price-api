package redis

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	redisstore "github.com/PapilioVPN/price-api/internal/platform/redis"
)

// ConfigurationCache borrows the process client. The hash is independent of all
// quote/run hashes; each field has its own native TTL, unaffected by cache hits.
type ConfigurationCache struct {
	Client *redis.Client
	Key    string
	TTL    time.Duration
}

func configurationField(id int64) string { return "fetcher:" + strconv.FormatInt(id, 10) }

func (c *ConfigurationCache) FindByFetcherID(ctx context.Context, id int64) (*domain.FetcherConfiguration, error) {
	data, err := c.Client.HGet(ctx, c.Key, configurationField(id)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var value domain.FetcherConfiguration
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	return &value, nil
}

func (c *ConfigurationCache) GetByFetcherIDs(ctx context.Context, ids []int64) ([]domain.FetcherConfiguration, error) {
	if len(ids) == 0 {
		return []domain.FetcherConfiguration{}, nil
	}
	fields := make([]string, len(ids))
	for i, id := range ids {
		fields[i] = configurationField(id)
	}
	data, err := c.Client.HMGet(ctx, c.Key, fields...).Result()
	if err != nil {
		return nil, err
	}
	values := make([]domain.FetcherConfiguration, 0, len(data))
	for _, raw := range data {
		if raw == nil {
			continue
		}
		var value domain.FetcherConfiguration
		if err := json.Unmarshal([]byte(raw.(string)), &value); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, nil
}

// FindSelection distinguishes a cached empty collection from a cache miss.
func (c *ConfigurationCache) FindSelection(ctx context.Context, field string) ([]domain.FetcherConfiguration, bool, error) {
	data, err := c.Client.HGet(ctx, c.Key, field).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var values []domain.FetcherConfiguration
	if err := json.Unmarshal(data, &values); err != nil {
		return nil, false, err
	}
	return values, true, nil
}

func (c *ConfigurationCache) Store(ctx context.Context, value domain.FetcherConfiguration) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return c.store(ctx, []string{configurationField(value.ID), string(data)})
}

func (c *ConfigurationCache) StoreMany(ctx context.Context, values []domain.FetcherConfiguration) error {
	fields, err := configurationFields(values)
	if err != nil {
		return err
	}
	return c.store(ctx, fields)
}

// StoreSelection stores the complete selection and its independently addressable
// records together. The next scalar/set read can reuse those materialized inputs.
func (c *ConfigurationCache) StoreSelection(ctx context.Context, field string, values []domain.FetcherConfiguration) error {
	fields := make([]string, 0, len(values)*2+2)
	var records []json.RawMessage
	if values != nil {
		records = make([]json.RawMessage, len(values))
	}
	for i, value := range values {
		encoded, err := json.Marshal(value)
		if err != nil {
			return err
		}
		fields = append(fields, configurationField(value.ID), string(encoded))
		records[i] = encoded
	}
	data, err := json.Marshal(records)
	if err != nil {
		return err
	}
	return c.store(ctx, append(fields, field, string(data)))
}

func configurationFields(values []domain.FetcherConfiguration) ([]string, error) {
	fields := make([]string, 0, len(values)*2)
	for _, value := range values {
		data, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		fields = append(fields, configurationField(value.ID), string(data))
	}
	return fields, nil
}

func (c *ConfigurationCache) store(ctx context.Context, fields []string) error {
	if len(fields) == 0 {
		return nil
	}
	return redisstore.Write(ctx, c.Client, func(pipe redis.Pipeliner) error {
		pipe.HSetEXWithArgs(ctx, c.Key, &redis.HSetEXOptions{ExpirationType: redis.HSetEXExpirationPX,
			ExpirationVal: c.TTL.Milliseconds()}, fields...)
		return nil
	})
}

// Forget invalidates every scalar, provider and active-set projection in one
// command. No price, run state or other module's configuration is removed.
func (c *ConfigurationCache) Forget(ctx context.Context) error {
	return redisstore.Write(ctx, c.Client, func(pipe redis.Pipeliner) error {
		pipe.Del(ctx, c.Key)
		return nil
	})
}
