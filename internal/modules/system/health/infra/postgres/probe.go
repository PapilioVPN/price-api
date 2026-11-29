package postgres

import (
	"context"
	_ "embed"
	"errors"
	"io"
	"net"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PapilioVPN/price-api/internal/modules/system/health/domain"
)

//go:embed queries/ping.sql
var pingSQL string

//go:embed queries/time.sql
var timeSQL string

type Probe struct{ Pool *pgxpool.Pool }

func (p Probe) Ping(ctx context.Context) (bool, error) {
	var value int
	err := p.Pool.QueryRow(ctx, pingSQL).Scan(&value)
	if unavailable(err) {
		return false, nil
	}
	return value == 1 && err == nil, err
}

func (p Probe) Time(ctx context.Context) (*domain.ServerTime, error) {
	var value domain.ServerTime
	err := p.Pool.QueryRow(ctx, timeSQL).Scan(&value.Time, &value.Timezone)
	if unavailable(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	value.Time = value.Time.UTC()
	return &value, nil
}

func unavailable(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	var network net.Error
	var connect *pgconn.ConnectError
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return strings.HasPrefix(pg.Code, "08") || strings.HasPrefix(pg.Code, "28") || pg.Code == "53300" || pg.Code == "57P03"
	}
	return errors.As(err, &network) || errors.As(err, &connect) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.EOF)
}
