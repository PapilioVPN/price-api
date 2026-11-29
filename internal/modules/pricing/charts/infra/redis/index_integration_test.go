//go:build integration

package redis_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	chartredis "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/redis"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestLegacyPendingIsIndexedWithoutChangingSamplesAndAcknowledgedWithItsIndex(t *testing.T) {
	ctx, client, count := testutil.Redis(t)
	buffer := &chartredis.Buffer{Client: client, Key: "chart-index-" + uuid.NewString(), ScanCount: 2}
	testutil.RedisKeyspace(t, client, buffer.Key)
	old := domain.Observation{ID: "old", AssetID: 1, Timestamp: 12, Price: 9007199254740993}
	data, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.HSet(ctx, buffer.Key, old.ID, data).Err(); err != nil {
		t.Fatal(err)
	}
	if err := buffer.IndexExisting(ctx); err != nil {
		t.Fatal(err)
	}
	if err := buffer.IndexExisting(ctx); err != nil {
		t.Fatal("startup backfill is not repeatable", err)
	}
	if got := client.HGet(ctx, buffer.Key, old.ID).Val(); got != string(data) {
		t.Fatal("backfill changed sample")
	}
	// Unrelated series must not affect the number of reads or decoded observations.
	for _, size := range []int{1, 10, 1000} {
		values := make([]domain.Observation, size)
		for i := range values {
			values[i] = domain.Observation{ID: fmt.Sprintf("other-%d", i), AssetID: 2, Timestamp: 12, Price: 1}
		}
		prepared, err := chartredis.Prepare(values)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.TxPipelined(ctx, func(pipe redis.Pipeliner) error { buffer.Queue(ctx, pipe, prepared); return nil }); err != nil {
			t.Fatal(err)
		}
		count.Reset()
		got, err := buffer.GetAssetPending(ctx, 1, domain.Range{From: 0, To: 100})
		if err != nil || len(got) != 1 || got[0] != old || count.Single.Load() != 2 {
			t.Fatal("series read scanned unrelated observations", size, got, err)
		}
	}
	if err := buffer.Remove(ctx, []domain.Observation{old}); err != nil {
		t.Fatal(err)
	}
	if client.HExists(ctx, buffer.Key, old.ID).Val() || client.Exists(ctx, buffer.Key+":a:1").Val() != 0 {
		t.Fatal("acknowledged sample/index retained")
	}
	if client.HLen(ctx, buffer.Key).Val() != 1000 {
		t.Fatal("other series removed")
	}
}
