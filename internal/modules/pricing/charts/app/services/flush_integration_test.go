//go:build integration

package services_test

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/postgres"
	chartredis "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/redis"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/redis"
	"github.com/PapilioVPN/price-api/internal/shared/money"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func chartBuffer(t *testing.T) (*chartredis.Buffer, *testutil.RedisCounter) {
	t.Helper()
	_, client, counter := testutil.Redis(t)
	buffer := &chartredis.Buffer{Client: client, Key: "test-chart-" + uuid.NewString()}
	testutil.RedisKeyspace(t, buffer.Client, buffer.Key)
	t.Cleanup(func() {
		if err := client.Del(context.Background(), buffer.Key).Err(); err != nil {
			t.Error(err)
		}
	})
	return buffer, counter
}

func TestChartCaptureSharesPriceTransactionAndFlushesClosedCandles(t *testing.T) {
	ctx, pool, _ := testutil.Postgres(t)
	buffer, counter := chartBuffer(t)
	prices := pricestore.Repository{Client: buffer.Client, Candles: buffer}
	code := uuid.NewString()
	t.Cleanup(func() {
		for _, key := range []string{"assets:price", "pricing:calculator:runs"} {
			_ = buffer.Client.HDel(context.Background(), key, code).Err()
		}
	})
	start := int64(1800000000000)
	fee := int64(-5)
	for i, price := range []int64{100, math.MaxInt64, 90, 120} {
		value := pricedomain.Result{RunID: fmt.Sprint(i), AssetID: 1, AssetCode: code, Status: pricedomain.StatusSuccess, Currency: "rial", CalculatedAt: time.UnixMilli(start + int64(i+1)*10000), Amounts: money.Amounts{Price: &price, Fee: &fee}}
		counter.Reset()
		if err := prices.Save(ctx, value); err != nil {
			t.Fatal(err)
		}
		if counter.Single.Load() != 0 || counter.Transactions.Load() != 1 {
			t.Fatal("capture added another price round trip", counter.Single.Load(), counter.Transactions.Load())
		}
		// Replaying the same saved observation replaces its pending field.
		if err := prices.Save(ctx, value); err != nil {
			t.Fatal(err)
		}
	}
	failed := pricedomain.Result{RunID: "failed", AssetID: 1, AssetCode: code, Status: pricedomain.StatusUnavailable, Error: &pricedomain.Failure{Kind: "unavailable"}}
	if err := prices.Save(ctx, failed); err != nil {
		t.Fatal(err)
	}
	current := domain.Observation{ID: "current", AssetID: 1, Timestamp: start + 65000, Price: 500}
	prepared, err := chartredis.Prepare([]domain.Observation{current})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := buffer.Client.TxPipelined(ctx, func(p redis.Pipeliner) error { buffer.Queue(ctx, p, prepared); return nil }); err != nil {
		t.Fatal(err)
	}
	if count := buffer.Client.HLen(ctx, buffer.Key).Val(); count != 5 {
		t.Fatal("failed attempt or replay created a sample", count)
	}
	repository := postgres.Repository{DB: pool}
	flush := &services.Flush{Pending: buffer, Candles: repository, Interval: time.Minute, BatchSize: 100}
	result, err := flush.Run(ctx, time.UnixMilli(start+60000))
	if err != nil || result.Observations != 4 || result.AssetCandles != 1 {
		t.Fatal(result, err)
	}
	rows, err := repository.GetAssetRange(ctx, 1, 60, start, start+120000)
	if err != nil || len(rows) != 1 || rows[0].Open != 100 || rows[0].High != math.MaxInt64 || rows[0].Low != 90 || rows[0].Close != 120 {
		t.Fatal("OHLC did not retain all original samples", rows, err)
	}
	if buffer.Client.HLen(ctx, buffer.Key).Val() != 1 {
		t.Fatal("current sample was acknowledged")
	}
	value, err := prices.GetPrice(ctx, code)
	if err != nil || value == nil || *value.Amounts.Price != 120 || *value.Amounts.Fee != -5 {
		t.Fatal("chart capture changed final price information", value, err)
	}
	// Late data merges with the existing SQL candle rather than replacing its endpoints.
	late, _ := chartredis.Prepare([]domain.Observation{{ID: "late", AssetID: 1, Timestamp: start + 25000, Price: -1}})
	if _, err := buffer.Client.TxPipelined(ctx, func(p redis.Pipeliner) error { buffer.Queue(ctx, p, late); return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := flush.Run(ctx, time.UnixMilli(start+60000)); err != nil {
		t.Fatal(err)
	}
	rows, err = repository.GetAssetRange(ctx, 1, 60, start, start+60000)
	if err != nil || len(rows) != 1 || rows[0].Open != 100 || rows[0].Close != 120 || rows[0].Low != -1 || rows[0].High != math.MaxInt64 {
		t.Fatal("late data discarded a previous extreme", rows, err)
	}
	if _, err := pool.Exec(ctx, "DROP TABLE asset_candles"); err != nil {
		t.Fatal(err)
	}
	if _, err := flush.Run(ctx, time.UnixMilli(start+120000)); err == nil {
		t.Fatal("SQL failure was hidden")
	}
	if buffer.Client.HLen(ctx, buffer.Key).Val() != 1 {
		t.Fatal("SQL failure discarded buffered data")
	}
}

func TestChartCaptureNativeBatchAndBoundedFlush(t *testing.T) {
	ctx, pool, _ := testutil.Postgres(t)
	for _, size := range []int{1, 10, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			buffer, counter := chartBuffer(t)
			prices := pricestore.Repository{Client: buffer.Client, Candles: buffer}
			values := make([]pricedomain.Result, size)
			codes := make([]string, size)
			for i := range values {
				price := int64(100 + i)
				codes[i] = uuid.NewString()
				values[i] = pricedomain.Result{AssetID: int64(i + 1), AssetCode: codes[i], RunID: "batch", Status: pricedomain.StatusSuccess, CalculatedAt: time.UnixMilli(1800000001000), Amounts: money.Amounts{Price: &price}}
			}
			t.Cleanup(func() {
				for _, key := range []string{"assets:price", "pricing:calculator:runs"} {
					_ = buffer.Client.HDel(context.Background(), key, codes...).Err()
				}
			})
			counter.Reset()
			if err := prices.SaveMany(ctx, values); err != nil {
				t.Fatal(err)
			}
			if counter.Single.Load() != 0 || counter.Transactions.Load() != 1 {
				t.Fatal("batch capture N+1", counter.Single.Load(), counter.Transactions.Load())
			}
			flush := &services.Flush{Pending: buffer, Candles: postgres.Repository{DB: pool}, Interval: time.Minute, BatchSize: 7}
			remaining := size
			for remaining > 0 {
				result, err := flush.Run(ctx, time.UnixMilli(1800000060000))
				if err != nil || result.Observations < 1 || result.Observations > 7 {
					t.Fatal("flush bound", result, err)
				}
				remaining -= result.Observations
			}
			if buffer.Client.HLen(ctx, buffer.Key).Val() != 0 {
				t.Fatal("bounded flush left closed samples")
			}
		})
	}
}

func TestChartSourceCaptureKeepsPartialPriceAndDistinctSymbols(t *testing.T) {
	ctx, pool, _ := testutil.Postgres(t)
	buffer, counter := chartBuffer(t)
	store := enginestore.Repository{Client: buffer.Client, Candles: buffer}
	prefix := uuid.NewString()
	price := int64(9007199254740993)
	input := enginedomain.FetcherObservation{Run: enginedomain.FetcherRun{RunID: "source", FetcherCode: prefix, Status: enginedomain.FetcherSuccess}, Extractors: []enginedomain.ExtractorObservation{}}
	for _, symbolID := range []int64{1, 2} {
		code := fmt.Sprintf("%s-%d", prefix, symbolID)
		input.Extractors = append(input.Extractors, enginedomain.ExtractorObservation{Run: enginedomain.ExtractorRun{RunID: "source", ExtractorCode: code, Status: enginedomain.ExtractorPartial}, Quote: enginedomain.Quote{RunID: "source", ProviderID: 1, SymbolID: symbolID, SymbolCode: code, ExtractorCode: code, ObservedAt: time.UnixMilli(1800000001000), Status: enginedomain.ExtractorPartial, Fields: enginedomain.Fields{Price: &enginedomain.FieldResult{Status: enginedomain.FieldAvailable, Value: &price}}}})
		t.Cleanup(func() {
			_ = buffer.Client.Del(context.Background(), "pricing:engine:quotes:"+code, "pricing:engine:extractors:"+code).Err()
		})
	}
	t.Cleanup(func() { _ = buffer.Client.Del(context.Background(), "pricing:engine:fetchers:"+prefix).Err() })
	counter.Reset()
	if err := store.Save(ctx, input); err != nil {
		t.Fatal(err)
	}
	if counter.Single.Load() != 0 || counter.Transactions.Load() != 1 {
		t.Fatal("source capture added round trips")
	}
	if err := store.SaveMany(ctx, []enginedomain.FetcherObservation{input}); err != nil {
		t.Fatal(err)
	}
	flush := &services.Flush{Pending: buffer, Candles: postgres.Repository{DB: pool}, Interval: time.Minute, BatchSize: 100}
	result, err := flush.Run(ctx, time.UnixMilli(1800000060000))
	if err != nil || result.SourceCandles != 2 || result.Observations != 2 {
		t.Fatal("source identity or replay handling", result, err)
	}
	for _, symbolID := range []int64{1, 2} {
		rows, err := (postgres.Repository{DB: pool}).GetSourceRange(ctx, 1, symbolID, 60, 1800000000000, 1800000060000)
		if err != nil || len(rows) != 1 || rows[0].Close != price {
			t.Fatal("source candle lost exact price", rows, err)
		}
	}
}
