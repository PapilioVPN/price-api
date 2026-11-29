//go:build integration

package testutil

import (
	"context"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	redisstore "github.com/PapilioVPN/price-api/internal/platform/redis"
)

// RedisKeyspace removes only a fixture's unique key and its child index keys.
func RedisKeyspace(t testing.TB, client *redis.Client, key string) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		var keys []string
		var cursor uint64
		for {
			page, next, err := client.Scan(ctx, cursor, key+"*", 100).Result()
			if err != nil {
				t.Error(err)
				return
			}
			for _, name := range page {
				if name == key || strings.HasPrefix(name, key+":") {
					keys = append(keys, name)
				}
			}
			if next == 0 {
				break
			}
			cursor = next
		}
		if len(keys) > 0 {
			if err := client.Del(ctx, keys...).Err(); err != nil {
				t.Error(err)
			}
		}
	})
}

// RedisCounter observes native client dispatches, not commands issued in a loop.
type RedisCounter struct {
	Single       atomic.Int64
	Pipelines    atomic.Int64
	Transactions atomic.Int64
}

func (c *RedisCounter) Reset() {
	c.Single.Store(0)
	c.Pipelines.Store(0)
	c.Transactions.Store(0)
}

func (*RedisCounter) DialHook(next redis.DialHook) redis.DialHook { return next }
func (c *RedisCounter) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		c.Single.Add(1)
		return next(ctx, cmd)
	}
}
func (c *RedisCounter) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, commands []redis.Cmder) error {
		c.Pipelines.Add(1)
		if len(commands) > 0 && commands[0].Name() == "multi" {
			c.Transactions.Add(1)
		}
		return next(ctx, commands)
	}
}

// Redis borrows the invocation's real Redis service. Tests own their unique keys;
// this helper never flushes a database or touches queue/runtime data.
func Redis(t testing.TB) (context.Context, *redis.Client, *RedisCounter) {
	t.Helper()
	url := os.Getenv("TEST_PRICE_REDIS_URL")
	if url == "" {
		t.Fatal("TEST_PRICE_REDIS_URL is required for integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	client, err := redisstore.Open(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	if err := client.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	// The pinned SDK has a dedicated pipeline pool. Warm both native paths before
	// counting repository dispatches, so connection handshakes are not counted.
	if _, err := client.Pipelined(ctx, func(pipe redis.Pipeliner) error {
		pipe.Ping(ctx)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	counter := &RedisCounter{}
	client.AddHook(counter)
	return ctx, client, counter
}
