// Package redis retains exact temporary observations until SQL persistence succeeds.
package redis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/redis/go-redis/v9"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	redisstore "github.com/PapilioVPN/price-api/internal/platform/redis"
)

type Buffer struct {
	Client    *redis.Client
	Key       string
	ScanCount int64
}

func validate(value domain.Observation) error {
	asset := value.AssetID > 0 && value.ProviderID == 0 && value.SymbolID == 0
	source := value.AssetID == 0 && value.ProviderID > 0 && value.SymbolID > 0
	if value.ID == "" || value.Timestamp < 0 || (!asset && !source) {
		return errors.New("invalid chart observation")
	}
	return nil
}

// Prepared retains encoded values and typed series membership without decoding
// those values again while queueing the native transaction.
type Prepared struct {
	values map[string]string
	series map[string][]string
}

func series(value domain.Observation) string {
	if value.AssetID > 0 {
		return fmt.Sprintf("a:%d", value.AssetID)
	}
	return fmt.Sprintf("s:%d:%d", value.ProviderID, value.SymbolID)
}

// Prepare completes validation/encoding before any cache command is submitted.
func Prepare(values []domain.Observation) (Prepared, error) {
	result := Prepared{values: make(map[string]string, len(values)), series: make(map[string][]string)}
	for _, value := range values {
		if err := validate(value); err != nil {
			return Prepared{}, err
		}
		data, err := json.Marshal(value)
		if err != nil {
			return Prepared{}, err
		}
		result.values[value.ID] = string(data)
		name := series(value)
		result.series[name] = append(result.series[name], value.ID)
	}
	return result, nil
}

func (b *Buffer) Queue(ctx context.Context, pipe redis.Pipeliner, prepared Prepared) {
	if len(prepared.values) != 0 {
		pipe.HSet(ctx, b.Key, prepared.values)
	}
	b.queueIndex(ctx, pipe, prepared.series)
}

func (b *Buffer) queueIndex(ctx context.Context, pipe redis.Pipeliner, groups map[string][]string) {
	for name, ids := range groups {
		pipe.SAdd(ctx, b.Key+":"+name, ids)
	}
}

// IndexExisting upgrades existing pending data at startup before workers start.
// Only IDs are indexed; observations remain stored once in the original hash.
func (b *Buffer) IndexExisting(ctx context.Context) error {
	var cursor uint64
	for {
		values, next, err := b.Client.HScan(ctx, b.Key, cursor, "", b.ScanCount).Result()
		if err != nil {
			return err
		}
		groups := make(map[string][]string)
		for i := 0; i < len(values); i += 2 {
			value, err := decodeObservation(values[i], values[i+1])
			if err != nil {
				return err
			}
			name := series(value)
			groups[name] = append(groups[name], value.ID)
		}
		if len(groups) > 0 {
			if err := redisstore.Write(ctx, b.Client, func(pipe redis.Pipeliner) error { b.queueIndex(ctx, pipe, groups); return nil }); err != nil {
				return err
			}
		}
		if next == 0 {
			return nil
		}
		cursor = next
	}
}

// GetPending scans a bounded set of closed observations. COUNT is a native Redis
// scan hint; the returned set is capped without deleting skipped/current samples.
func (b *Buffer) GetPending(ctx context.Context, before, limit int64) ([]domain.Observation, error) {
	var result []domain.Observation
	var cursor uint64
	seen := map[string]bool{}
	for {
		values, next, err := b.Client.HScan(ctx, b.Key, cursor, "", limit).Result()
		if err != nil {
			return nil, err
		}
		for i := 0; i < len(values); i += 2 {
			id, encoded := values[i], values[i+1]
			if seen[id] {
				continue
			}
			seen[id] = true
			value, err := decodeObservation(id, encoded)
			if err != nil {
				return nil, err
			}
			if value.Timestamp < before {
				result = append(result, value)
			}
			if int64(len(result)) >= limit {
				return result, nil
			}
		}
		if next == 0 {
			return result, nil
		}
		cursor = next
	}
}

func decodeObservation(id, encoded string) (domain.Observation, error) {
	var value domain.Observation
	if err := json.Unmarshal([]byte(encoded), &value); err != nil {
		return value, fmt.Errorf("decode chart observation: %w", err)
	}
	if value.ID != id {
		return value, fmt.Errorf("mismatched chart observation identity")
	}
	return value, validate(value)
}

// Remove acknowledges only the exact samples included in a successful SQL write.
// Concurrent or late observations have different IDs and remain in the buffer.
func (b *Buffer) Remove(ctx context.Context, values []domain.Observation) error {
	if len(values) == 0 {
		return nil
	}
	ids := make([]string, len(values))
	groups := make(map[string][]string)
	for i, value := range values {
		ids[i] = value.ID
		name := series(value)
		groups[name] = append(groups[name], value.ID)
	}
	return redisstore.Write(ctx, b.Client, func(pipe redis.Pipeliner) error {
		pipe.HDel(ctx, b.Key, ids...)
		for name, members := range groups {
			pipe.SRem(ctx, b.Key+":"+name, members)
		}
		return nil
	})
}
