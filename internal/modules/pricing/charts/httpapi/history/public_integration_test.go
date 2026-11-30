//go:build integration

package history_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/httpapi/history"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/postgres"
	chartredis "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/redis"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
	"github.com/PapilioVPN/price-api/internal/shared/money"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestPublicAssetHistoryAndCurrentCandleByCode(t *testing.T) {
	ctx, pool, sqlCount := testutil.Postgres(t)
	_, cache, redisCount := testutil.Redis(t)
	code := uuid.NewString() + "/ط%2F"
	if _, err := pool.Exec(ctx, `INSERT INTO assets(id,title,code) VALUES (1,'Gold',$1),(2,'Empty','empty')`, code); err != nil {
		t.Fatal(err)
	}
	store := postgres.Repository{DB: pool}
	prices := pricestore.Repository{Client: cache}
	price := int64(160)
	if err := prices.Save(ctx, pricedomain.Result{RunID: "cached", AssetID: 1, AssetCode: code, Status: pricedomain.StatusSuccess, Currency: "rial", Amounts: money.Amounts{Price: &price}}); err != nil {
		t.Fatal(err)
	}
	buffer := &chartredis.Buffer{Client: cache, Key: "public-chart-" + uuid.NewString(), ScanCount: 1000}
	testutil.RedisKeyspace(t, buffer.Client, buffer.Key)
	t.Cleanup(func() {
		cache.Del(context.Background(), buffer.Key)
		cache.HDel(context.Background(), "assets:price", code)
		cache.HDel(context.Background(), "pricing:calculator:runs", code)
	})
	now := time.Now().UTC()
	day := now.Truncate(24 * time.Hour).UnixMilli()
	for _, c := range []domain.Candle{
		{Timestamp: day - 86400000, IntervalSeconds: 60, Open: 99, High: 99, Low: 99, Close: 99, FirstSampleAt: day - 86400000, LastSampleAt: day - 86400000},
		{Timestamp: day, IntervalSeconds: 60, Open: 100, High: 200, Low: 90, Close: 120, FirstSampleAt: day, LastSampleAt: day},
	} {
		if err := store.SaveAsset(ctx, domain.AssetCandle{AssetID: 1, Candle: c}); err != nil {
			t.Fatal(err)
		}
	}
	prepared, err := chartredis.Prepare([]domain.Observation{{ID: "a:1:live", AssetID: 1, Timestamp: day, Price: price}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cache.TxPipelined(ctx, func(pipe redis.Pipeliner) error { buffer.Queue(ctx, pipe, prepared); return nil }); err != nil {
		t.Fatal(err)
	}
	query := services.Reads{Store: store, Prices: prices, Pending: buffer, BaseInterval: time.Minute, MaxReadCandles: 600000, Periods: map[string]services.Period{
		"daily": {Span: 24 * time.Hour, Interval: 24 * time.Hour}, "archive": {Months: 12},
	}}
	router := chi.NewRouter()
	history.RegisterPublicRoutes(router, history.Public{Query: query}, time.Second)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	prefix := "/assets/" + url.PathEscape(code) + "/charts/"
	sqlCount.Count.Store(0)
	redisCount.Reset()
	w := get(prefix + "candles/current?type=daily")
	var current httpresponse.Response[history.Candle, history.Metadata]
	if err := json.Unmarshal(w.Body.Bytes(), &current); err != nil || w.Code != 200 || !current.Success || current.Meta == nil {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	c := current.Data
	if c.Timestamp != day || c.Open != 100 || c.High != 200 || c.Low != 90 || c.Close != price || c.IsClosed || current.Meta.From != day || current.Meta.PointCount != 1 || *current.Meta.IsLastCandleClosed {
		t.Fatal("current candle lost persisted/pending OHLC", w.Body.String())
	}
	if sqlCount.Count.Load() != 3 || redisCount.Single.Load() != 3 || redisCount.Transactions.Load() != 0 || redisCount.Pipelines.Load() != 0 {
		t.Fatal("current read has extra I/O or writes", sqlCount.Count.Load(), redisCount.Single.Load())
	}
	w = get(prefix + "candles?type=daily")
	var candles history.Candles
	if err := json.Unmarshal(w.Body.Bytes(), &candles); err != nil || w.Code != 200 || len(candles.Data) != 2 || candles.Data[0].Close != 99 || candles.Data[1].Close != price {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	w = get(prefix + "line?type=daily")
	var line history.Line
	if err := json.Unmarshal(w.Body.Bytes(), &line); err != nil || w.Code != 200 || len(line.Data) != 2 || line.Data[1].Value != price {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	month, err := query.CurrentAssetByCode(ctx, code, "archive", now.Add(time.Millisecond))
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	if err != nil || month.Metadata.From != start || month.Metadata.IntervalMonths != 1 || len(month.Candles) != 1 {
		t.Fatal("current calendar bucket is incorrect", month, err)
	}
	for _, path := range []string{"/assets/missing/charts/line?type=daily", "/assets/empty/charts/candles/current?type=daily"} {
		w = get(path)
		if w.Code != 404 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	for _, suffix := range []string{"line", "line?type=unknown", "candles?type=daily&from=0"} {
		sqlCount.Count.Store(0)
		w = get(prefix + suffix)
		if w.Code != 400 || sqlCount.Count.Load() != 0 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if _, err := pool.Exec(ctx, "UPDATE assets SET is_hidden=TRUE WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"line?type=daily", "candles?type=daily", "candles/current?type=daily"} {
		redisCount.Reset()
		w = get(prefix + suffix)
		if w.Code != 404 || redisCount.Single.Load() != 0 {
			t.Fatal("hidden asset exposed history", w.Code, w.Body.String())
		}
	}
	if _, err := query.Asset(ctx, 1, "daily", now.Add(time.Millisecond)); err != nil {
		t.Fatal("visibility broke the administrative read", err)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("public chart retained SQL connection")
	}
}
