//go:build integration

package testutil

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PapilioVPN/price-api/internal/platform/migrations"
	platformpg "github.com/PapilioVPN/price-api/internal/platform/postgres"
	migrationfiles "github.com/PapilioVPN/price-api/migrations/postgres"
)

type QueryCounter struct{ Count atomic.Int64 }

func (c *QueryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.Count.Add(1)
	return ctx
}

func (*QueryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

var schemaSequence atomic.Int64

// Postgres prepares the release's real migrations in an isolated schema.
func Postgres(t testing.TB) (context.Context, *pgxpool.Pool, *QueryCounter) {
	t.Helper()
	ctx, pool, counter := PostgresSchema(t)
	provider, err := migrations.Open(pool, migrationfiles.Files)
	if err != nil {
		t.Fatal(err)
	}
	_, applyErr := provider.Up(ctx)
	closeErr := provider.Close()
	if applyErr != nil || closeErr != nil {
		t.Fatalf("prepare migrated schema: apply=%v close=%v", applyErr, closeErr)
	}
	counter.Count.Store(0)
	return ctx, pool, counter
}

// PostgresSchema prepares an empty isolated schema for migration lifecycle tests.
func PostgresSchema(t testing.TB) (context.Context, *pgxpool.Pool, *QueryCounter) {
	t.Helper()
	url := os.Getenv("TEST_PRICE_POSTGRES_URL")
	if url == "" {
		t.Fatal("TEST_PRICE_POSTGRES_URL is required for integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("price_test_%d_%d", os.Getpid(), schemaSequence.Add(1))
	config.MaxConns = 1
	config.MinConns = 0
	config.AfterConnect = platformpg.ConfigureUTCTimestamps
	config.ConnConfig.RuntimeParams["search_path"] = schema
	counter := &QueryCounter{}
	config.ConnConfig.Tracer = counter
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		if _, err := pool.Exec(cleanup, "DROP SCHEMA IF EXISTS "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); err != nil {
			t.Errorf("clean repository schema: %v", err)
		}
		pool.Close()
	})
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	counter.Count.Store(0)
	return ctx, pool, counter
}
