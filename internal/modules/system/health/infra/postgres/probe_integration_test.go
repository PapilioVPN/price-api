//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	probe "github.com/PapilioVPN/price-api/internal/modules/system/health/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/platform/postgres"
)

func TestNativePostgresClockAndConnectionRelease(t *testing.T) {
	url := os.Getenv("TEST_PRICE_POSTGRES_URL")
	if url == "" {
		t.Fatal("TEST_PRICE_POSTGRES_URL is required for integration tests")
	}
	pool, err := postgres.Open(context.Background(), url, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	p := probe.Probe{Pool: pool}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if ok, err := p.Ping(ctx); err != nil || !ok {
		t.Fatalf("ping = %v, %v", ok, err)
	}
	clock, err := p.Time(ctx)
	if err != nil || clock == nil {
		t.Fatalf("clock = %v, %v", clock, err)
	}
	if time.Since(clock.Time).Abs() > 5*time.Second || clock.Timezone == "" {
		t.Fatalf("invalid PG clock: %+v", clock)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("probe retained a pooled connection")
	}
	canceled, stop := context.WithCancel(context.Background())
	stop()
	if _, err := p.Ping(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation was swallowed: %v", err)
	}
}
