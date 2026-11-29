//go:build integration

package bootstrap_test

import (
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/PapilioVPN/price-api/internal/bootstrap"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestMigrationCommandCompositionAndConcurrentRequests(t *testing.T) {
	ctx, pool, _ := testutil.PostgresSchema(t)
	var schema string
	if err := pool.QueryRow(ctx, "SELECT current_schema()").Scan(&schema); err != nil {
		t.Fatal(err)
	}
	databaseURL, err := url.Parse(os.Getenv("TEST_PRICE_POSTGRES_URL"))
	if err != nil {
		t.Fatal(err)
	}
	query := databaseURL.Query()
	query.Set("search_path", schema)
	databaseURL.RawQuery = query.Encode()
	cfg := testConfig(t, strings.Repeat("a", 32))
	cfg.Postgres.URL = databaseURL.String()
	cfg.Postgres.MaxConnections = 1
	// Migration composition must not connect to Redis or start HTTP/jobs.
	cfg.Redis.URL = "redis://127.0.0.1:1/0"
	cfg.Jobs.RedisURL = "redis://127.0.0.1:1/1"
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- bootstrap.Migrate(ctx, cfg) }()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatalf("native migration lock failed to serialize requests: %v", err)
		}
	}
	if _, err := pool.Exec(ctx, "INSERT INTO assets (title, code) VALUES ('Gold', 'GOLD')"); err != nil {
		t.Fatal(err)
	}
	if err := bootstrap.Migrate(ctx, cfg); err != nil {
		t.Fatalf("repeat migration command: %v", err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM assets").Scan(&count); err != nil || count != 1 {
		t.Fatalf("repeat command changed catalog data: %d, %v", count, err)
	}
}
