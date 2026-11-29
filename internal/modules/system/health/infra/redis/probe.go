package redis

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"

	"github.com/redis/go-redis/v9"
)

type Probe struct{ Client *redis.Client }

func (p Probe) Ping(ctx context.Context) (bool, error) {
	value, err := p.Client.Ping(ctx).Result()
	if err != nil && !errors.Is(err, context.Canceled) {
		var network net.Error
		if errors.As(err, &network) || errors.Is(err, io.EOF) || errors.Is(err, context.DeadlineExceeded) ||
			strings.HasPrefix(err.Error(), "NOAUTH ") || strings.HasPrefix(err.Error(), "WRONGPASS ") {
			return false, nil
		}
	}
	return value == "PONG" && err == nil, err
}
