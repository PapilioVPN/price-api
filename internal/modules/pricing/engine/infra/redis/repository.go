// Package redis stores latest engine observations and execution statistics in
// native Redis hashes. It borrows the process-owned client and sets no expiry.
package redis

import (
	"github.com/redis/go-redis/v9"

	chartredis "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/redis"
)

type Repository struct {
	Client  *redis.Client
	Candles *chartredis.Buffer
}

func quotesKey(symbolCode string) string { return "pricing:engine:quotes:" + symbolCode }
func fetcherKey(code string) string      { return "pricing:engine:fetchers:" + code }
func extractorKey(code string) string    { return "pricing:engine:extractors:" + code }
