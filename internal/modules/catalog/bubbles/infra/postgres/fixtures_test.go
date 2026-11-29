//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	bubblepg "github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func repositoryFixture(t *testing.T) (context.Context, *pgxpool.Pool, bubblepg.Repository, *testutil.QueryCounter) {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	return ctx, pool, bubblepg.Repository{DB: pool}, counter
}

func assertQueryCount(t *testing.T, pool *pgxpool.Pool, counter *testutil.QueryCounter, want int64) {
	t.Helper()
	if got := counter.Count.Load(); got != want {
		t.Fatalf("executed %d queries, want %d", got, want)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("repository retained a pooled connection")
	}
}
