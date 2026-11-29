package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Open constructs the process-owned native pool. Health probes report availability separately.
func Open(ctx context.Context, url string, maxConnections int32) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, errors.New("invalid postgres connection settings")
	}
	cfg.MaxConns = maxConnections
	cfg.MinConns = 0
	cfg.AfterConnect = ConfigureUTCTimestamps
	return pgxpool.NewWithConfig(ctx, cfg)
}

// ConfigureUTCTimestamps is a native pgx AfterConnect hook. Database timestamps
// use UTC, preserving their instants across JSON/cache round trips on any host.
func ConfigureUTCTimestamps(_ context.Context, conn *pgx.Conn) error {
	conn.TypeMap().RegisterType(&pgtype.Type{Name: "timestamptz", OID: pgtype.TimestamptzOID,
		Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC}})
	return nil
}
