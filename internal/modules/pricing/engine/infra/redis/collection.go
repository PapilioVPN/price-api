package redis

import (
	"context"

	"github.com/redis/go-redis/v9"

	chartdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	chartredis "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	redisstore "github.com/PapilioVPN/price-api/internal/platform/redis"
)

// SaveMany prepares the entire collection before submitting one native transaction.
// It never invokes Save or performs a read for each observation.
func (r Repository) SaveMany(ctx context.Context, inputs []domain.FetcherObservation) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(inputs) == 0 {
		return nil
	}
	var samples []chartdomain.Observation
	prepared := make([]observationWrite, 0, len(inputs))
	for _, input := range inputs {
		value, err := prepare(input)
		if err != nil {
			return err
		}
		prepared = append(prepared, value)
		if r.Candles != nil {
			samples = append(samples, chartObservations(input)...)
		}
	}
	pending, err := chartredis.Prepare(samples)
	if err != nil {
		return err
	}
	return redisstore.Write(ctx, r.Client, func(pipe redis.Pipeliner) error {
		for _, value := range prepared {
			value.queue(ctx, pipe)
		}
		if r.Candles != nil {
			r.Candles.Queue(ctx, pipe, pending)
		}
		return nil
	})
}

func (r Repository) GetFetcherStates(ctx context.Context, codes []string) (map[string]domain.FetcherState, error) {
	result := make(map[string]domain.FetcherState)
	if len(codes) == 0 {
		return result, nil
	}
	commands := make(map[string]*redis.MapStringStringCmd, len(codes))
	_, err := r.Client.Pipelined(ctx, func(pipe redis.Pipeliner) error {
		for _, code := range codes {
			if _, exists := commands[code]; !exists {
				commands[code] = pipe.HGetAll(ctx, fetcherKey(code))
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for code, command := range commands {
		value, err := decodeFetcher(command.Val())
		if err != nil {
			return nil, err
		}
		if value != nil {
			result[code] = *value
		}
	}
	return result, nil
}

func (r Repository) GetExtractorStates(ctx context.Context, codes []string) (map[string]domain.ExtractorState, error) {
	result := make(map[string]domain.ExtractorState)
	if len(codes) == 0 {
		return result, nil
	}
	commands := make(map[string]*redis.MapStringStringCmd, len(codes))
	_, err := r.Client.Pipelined(ctx, func(pipe redis.Pipeliner) error {
		for _, code := range codes {
			if _, exists := commands[code]; !exists {
				commands[code] = pipe.HGetAll(ctx, extractorKey(code))
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for code, command := range commands {
		value, err := decodeExtractor(command.Val())
		if err != nil {
			return nil, err
		}
		if value != nil {
			result[code] = *value
		}
	}
	return result, nil
}

// GetQuotesBySymbolCodes reads complete symbol hashes in one pipeline. Empty
// symbols are omitted; no key scan, per-symbol round trip or SQL read is needed.
func (r Repository) GetQuotesBySymbolCodes(ctx context.Context, codes []string) (map[string][]domain.Quote, error) {
	result := make(map[string][]domain.Quote)
	if len(codes) == 0 {
		return result, nil
	}
	commands := make(map[string]*redis.MapStringStringCmd, len(codes))
	_, err := r.Client.Pipelined(ctx, func(pipe redis.Pipeliner) error {
		for _, code := range codes {
			if _, exists := commands[code]; !exists {
				commands[code] = pipe.HGetAll(ctx, quotesKey(code))
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for code, command := range commands {
		quotes, err := decodeQuotes(command.Val())
		if err != nil {
			return nil, err
		}
		if len(quotes) != 0 {
			result[code] = quotes
		}
	}
	return result, nil
}
