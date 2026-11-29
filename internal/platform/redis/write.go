package redis

import (
	"context"

	"github.com/redis/go-redis/v9"
)

// Write submits prepared commands in the SDK's MULTI/EXEC pipeline. Callers must
// validate and serialize before entering this boundary: Redis does not roll back
// commands on execution errors. This adds no retry or deduplication policy.
func Write(ctx context.Context, client *redis.Client, queue func(redis.Pipeliner) error) error {
	_, err := client.TxPipelined(ctx, queue)
	return err
}
