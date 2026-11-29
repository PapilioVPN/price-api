//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/platform/postgres"
)

func TestPoolTimestampJSONRoundTripPreservesInstantAndUTC(t *testing.T) {
	url := os.Getenv("TEST_PRICE_POSTGRES_URL")
	if url == "" {
		t.Fatal("TEST_PRICE_POSTGRES_URL is required for integration tests")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	pool, err := postgres.Open(ctx, url, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	// Text results include the server's session offset; both native codecs must
	// produce the same UTC instant and preserve PostgreSQL microsecond precision.
	if _, err := conn.Exec(ctx, "SET TIME ZONE 'Asia/Tehran'"); err != nil {
		t.Fatal(err)
	}
	input := time.Date(2026, 11, 17, 15, 4, 3, 123456000, time.FixedZone("input", 12600))
	for _, tc := range []struct {
		name   string
		format int16
	}{
		{"binary", pgx.BinaryFormatCode},
		{"text", pgx.TextFormatCode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var timestamp time.Time
			if err := conn.QueryRow(ctx, "SELECT $1::timestamptz", pgx.QueryResultFormats{tc.format}, input).Scan(&timestamp); err != nil {
				t.Fatal(err)
			}
			if !timestamp.Equal(input) || timestamp.Location() != time.UTC {
				t.Fatalf("database changed the instant or returned host-local time: %v (%v)", timestamp, timestamp.Location())
			}
			encoded, err := json.Marshal(timestamp)
			if err != nil {
				t.Fatal(err)
			}
			var decoded time.Time
			if err := json.Unmarshal(encoded, &decoded); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(timestamp, decoded) {
				t.Fatalf("JSON/cache round trip changed timestamp representation: before=%#v after=%#v", timestamp, decoded)
			}
		})
	}
}
