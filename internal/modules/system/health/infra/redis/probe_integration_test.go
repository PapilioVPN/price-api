//go:build integration

package redis_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	probe "github.com/PapilioVPN/price-api/internal/modules/system/health/infra/redis"
	"github.com/PapilioVPN/price-api/internal/platform/redis"
)

func TestNativeRedisPingAndCancellation(t *testing.T) {
	url := os.Getenv("TEST_PRICE_REDIS_URL")
	if url == "" {
		t.Fatal("TEST_PRICE_REDIS_URL is required for integration tests")
	}
	client, err := redis.Open(url)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	p := probe.Probe{Client: client}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if ok, err := p.Ping(ctx); err != nil || !ok {
		t.Fatalf("ping = %v, %v", ok, err)
	}
	canceled, stop := context.WithCancel(context.Background())
	stop()
	if _, err := p.Ping(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation was swallowed: %v", err)
	}
}
