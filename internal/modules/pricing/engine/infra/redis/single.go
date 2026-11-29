package redis

import (
	"context"

	"github.com/redis/go-redis/v9"

	chartredis "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	redisstore "github.com/PapilioVPN/price-api/internal/platform/redis"
)

// Save replaces one fetcher's observations and updates counters without a read.
// Latest submitted state wins; this does not compare timestamps or deduplicate runs.
func (r Repository) Save(ctx context.Context, input domain.FetcherObservation) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	prepared, err := prepare(input)
	if err != nil {
		return err
	}
	var pending chartredis.Prepared
	if r.Candles != nil {
		pending, err = chartredis.Prepare(chartObservations(input))
		if err != nil {
			return err
		}
	}
	return redisstore.Write(ctx, r.Client, func(pipe redis.Pipeliner) error {
		prepared.queue(ctx, pipe)
		if r.Candles != nil {
			r.Candles.Queue(ctx, pipe, pending)
		}
		return nil
	})
}

func (r Repository) GetFetcherState(ctx context.Context, code string) (*domain.FetcherState, error) {
	values, err := r.Client.HGetAll(ctx, fetcherKey(code)).Result()
	if err != nil {
		return nil, err
	}
	return decodeFetcher(values)
}

func (r Repository) GetExtractorState(ctx context.Context, code string) (*domain.ExtractorState, error) {
	values, err := r.Client.HGetAll(ctx, extractorKey(code)).Result()
	if err != nil {
		return nil, err
	}
	return decodeExtractor(values)
}

// GetQuotesBySymbolCode returns every extractor's latest complete observation for
// one symbol, including failed/closed results. Calculator policy selects eligibility.
func (r Repository) GetQuotesBySymbolCode(ctx context.Context, code string) ([]domain.Quote, error) {
	values, err := r.Client.HGetAll(ctx, quotesKey(code)).Result()
	if err != nil {
		return nil, err
	}
	return decodeQuotes(values)
}
