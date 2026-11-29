//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	symbolpg "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func repositoryFixture(t *testing.T) (context.Context, *pgxpool.Pool, symbolpg.Repository, *testutil.QueryCounter, int64) {
	t.Helper()
	ctx, pool, counter := testutil.Postgres(t)
	var assetID int64
	if err := pool.QueryRow(ctx, "INSERT INTO assets (title, code) VALUES ($1, $2) RETURNING id",
		"Gold", "GOLD").Scan(&assetID); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	return ctx, pool, symbolpg.Repository{DB: pool}, counter, assetID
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
