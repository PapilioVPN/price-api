//go:build integration

package redis_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	chartredis "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/redis"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestPendingReadsScopeRangePrecisionAndNativeIndex(t *testing.T) {
	ctx, client, count := testutil.Redis(t)
	buffer := &chartredis.Buffer{Client: client, Key: "chart-pending-" + uuid.NewString(), ScanCount: 1000}
	testutil.RedisKeyspace(t, buffer.Client, buffer.Key)
	t.Cleanup(func() { client.Del(context.Background(), buffer.Key) })
	input := domain.Range{From: 0, To: 1000, IntervalSeconds: 60}
	for _, size := range []int{1, 10, 100} {
		if err := client.Del(ctx, buffer.Key).Err(); err != nil {
			t.Fatal(err)
		}
		var observations []domain.Observation
		for i := 0; i < size; i++ {
			for _, value := range []domain.Observation{
				{ID: fmt.Sprintf("a:1:%d:run", i), AssetID: 1},
				{ID: fmt.Sprintf("s:1:1:%d:run", i), ProviderID: 1, SymbolID: 1},
			} {
				value.Timestamp, value.Price = int64(i), math.MaxInt64
				observations = append(observations, value)
			}
		}
		observations = append(observations, domain.Observation{ID: "a:1:1000:future", AssetID: 1, Timestamp: 1000, Price: 0})
		prepared, err := chartredis.Prepare(observations)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.TxPipelined(ctx, func(p redis.Pipeliner) error { buffer.Queue(ctx, p, prepared); return nil }); err != nil {
			t.Fatal(err)
		}
		// Prefixes must isolate other assets and both source identity components.
		if err := client.HSet(ctx, buffer.Key, "a:10:bad", "invalid-json", "s:1:10:bad", "invalid-json", "s:10:1:bad", "invalid-json").Err(); err != nil {
			t.Fatal(err)
		}
		for _, read := range []func(context.Context) ([]domain.Observation, error){
			func(ctx context.Context) ([]domain.Observation, error) { return buffer.GetAssetPending(ctx, 1, input) },
			func(ctx context.Context) ([]domain.Observation, error) {
				return buffer.GetSourcePending(ctx, 1, 1, input)
			},
		} {
			count.Reset()
			got, err := read(ctx)
			if err != nil || len(got) != size || count.Single.Load() != 2 || count.Transactions.Load() != 0 || count.Pipelines.Load() != 0 {
				t.Fatalf("scope/dispatch regression: size=%d rows=%d dispatches=%d err=%v", size, len(got), count.Single.Load(), err)
			}
			for i, value := range got {
				if value.Price != math.MaxInt64 || value.Timestamp != int64(i) {
					t.Fatal("exact price or observation ordering changed", value)
				}
			}
			cancelled, cancel := context.WithCancel(ctx)
			cancel()
			if _, err := read(cancelled); !errors.Is(err, context.Canceled) {
				t.Fatal("cancellation lost", err)
			}
		}
	}
	// The legacy backfill COUNT hint must not limit indexed series reads.
	buffer.ScanCount = 1
	if got, err := buffer.GetAssetPending(ctx, 1, input); err != nil || len(got) != 100 {
		t.Fatal("series index truncated pending observations", len(got), err)
	}
	if err := client.HSet(ctx, buffer.Key, "a:1:bad", "invalid-json").Err(); err != nil {
		t.Fatal(err)
	}
	if err := client.SAdd(ctx, buffer.Key+":a:1", "a:1:bad").Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := buffer.GetAssetPending(ctx, 1, input); err == nil {
		t.Fatal("corrupt matching observation was silently dropped")
	}
}
