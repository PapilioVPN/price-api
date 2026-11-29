//go:build integration

package history_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/calculation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/commands"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/queries"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/httpapi/history"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/postgres"
	chartredis "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/redis"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/redis"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/money"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

// Commit and acknowledge after the real Redis snapshot but before the SQL read.
type flushDuringRead struct {
	*chartredis.Buffer
	flush *commands.Flush
	at    time.Time
}

func (p flushDuringRead) GetAssetPending(ctx context.Context, id int64, input domain.Range) ([]domain.Observation, error) {
	values, err := p.Buffer.GetAssetPending(ctx, id, input)
	if err != nil {
		return nil, err
	}
	_, err = p.flush.Run(ctx, p.at)
	return values, err
}

func TestLiveChartsPreserveOHLCThroughNativeFlushAndHTTP(t *testing.T) {
	ctx, pool, sqlCount := testutil.Postgres(t)
	_, cache, redisCount := testutil.Redis(t)
	code := uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO assets(id,title,code) VALUES(1,'Gold',$1)`, code); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO source_groups(id,title,code) VALUES(1,'World','world');
INSERT INTO providers(id,group_id,title,code) VALUES(1,1,'Provider','provider');
INSERT INTO symbols(id,asset_id,title,code,currency) VALUES(1,1,'Gold','gold','usd');`); err != nil {
		t.Fatal(err)
	}
	buffer := &chartredis.Buffer{Client: cache, Key: "chart-live-" + code, ScanCount: 1000}
	prices := pricestore.Repository{Client: cache, Candles: buffer}
	engine := enginestore.Repository{Client: cache, Candles: buffer}
	store := postgres.Repository{DB: pool}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		cache.Del(cleanup, buffer.Key, "pricing:engine:quotes:"+code, "pricing:engine:extractors:"+code, "pricing:engine:fetchers:"+code)
		cache.HDel(cleanup, "assets:price", code)
		cache.HDel(cleanup, "pricing:calculator:runs", code)
	})
	write := func(at time.Time, n int64, run string) {
		t.Helper()
		if err := prices.Save(ctx, pricedomain.Result{RunID: run, AssetID: 1, AssetCode: code,
			Status: pricedomain.StatusSuccess, Currency: "rial", CalculatedAt: at, Amounts: money.Amounts{Price: &n}}); err != nil {
			t.Fatal(err)
		}
		quote := enginedomain.Quote{RunID: run, ProviderID: 1, SymbolID: 1, SymbolCode: code,
			ExtractorCode: code, FetcherCode: code, Status: enginedomain.ExtractorSuccess, ObservedAt: at,
			Fields: enginedomain.Fields{Price: &enginedomain.FieldResult{Status: enginedomain.FieldAvailable, Value: &n}}}
		if err := engine.Save(ctx, enginedomain.FetcherObservation{
			Run:        enginedomain.FetcherRun{FetcherCode: code, Status: enginedomain.FetcherSuccess},
			Extractors: []enginedomain.ExtractorObservation{{Quote: quote, Run: enginedomain.ExtractorRun{ExtractorCode: code, Status: enginedomain.ExtractorSuccess}}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Fixed future window makes the handoff independent of real minute boundaries.
	start := time.Now().UTC().AddDate(1, 0, 0).Truncate(24 * time.Hour).UnixMilli()
	for i, n := range []int64{100, 180, 90, 150} {
		write(time.UnixMilli(start+10000+int64(i)*60000), n, fmt.Sprint(i))
	}
	first := calculation.FromObservation(domain.Observation{Timestamp: start + 10000, Price: 100}, 60)
	// A committed sample can still be present in Redis until acknowledgement.
	if err := store.SaveAsset(ctx, domain.AssetCandle{AssetID: 1, Candle: first}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveSource(ctx, domain.SourceCandle{ProviderID: 1, SymbolID: 1, Candle: first}); err != nil {
		t.Fatal(err)
	}
	q := queries.Reads{Store: store, Prices: prices, Pending: buffer, BaseInterval: time.Minute, MaxReadCandles: 600000,
		Periods: map[string]queries.Period{"daily": {Span: time.Hour, Interval: 5 * time.Minute}, "yearly": {Span: 365 * 24 * time.Hour, Interval: 24 * time.Hour}}}
	now := time.UnixMilli(start + 210000)
	for _, read := range []func() (domain.Chart, error){
		func() (domain.Chart, error) { return q.Asset(ctx, 1, "daily", now) },
		func() (domain.Chart, error) { return q.Source(ctx, 1, 1, "daily", now) },
	} {
		sqlCount.Count.Store(0)
		redisCount.Reset()
		value, err := read()
		if err != nil || len(value.Candles) != 1 {
			t.Fatal("live sample or series missing", value, err)
		}
		c, m := value.Candles[0], value.Metadata
		if c.Open != 100 || c.High != 180 || c.Low != 90 || c.Close != 150 || m.PointCount != 1 ||
			*m.Close != 150 || *m.Change != 50 || *m.ChangeBPS != 5000 || *m.IsLastCandleClosed ||
			sqlCount.Count.Load() != 3 || redisCount.Transactions.Load() != 0 || redisCount.Pipelines.Load() != 0 {
			t.Fatal("live OHLC/metadata/read-only contract changed", c, m)
		}
	}
	if cache.HLen(ctx, buffer.Key).Val() != 8 {
		t.Fatal("GET acknowledged pending observations")
	}
	before, err := q.Asset(ctx, 1, "daily", now)
	if err != nil {
		t.Fatal(err)
	}
	flush := &commands.Flush{Pending: buffer, Candles: store, Interval: time.Minute, BatchSize: 100}
	handoff := q
	handoff.Pending = flushDuringRead{Buffer: buffer, flush: flush, at: time.UnixMilli(start + 300000)}
	during, err := handoff.Asset(ctx, 1, "daily", now)
	if err != nil || !reflect.DeepEqual(during, before) {
		t.Fatal("native flush between Redis and SQL lost or duplicated samples", err)
	}
	if cache.HLen(ctx, buffer.Key).Val() != 0 {
		t.Fatal("flush did not acknowledge saved samples")
	}
	for _, read := range []func() (domain.Chart, error){
		func() (domain.Chart, error) { return q.Asset(ctx, 1, "daily", time.UnixMilli(start+300000)) },
		func() (domain.Chart, error) { return q.Source(ctx, 1, 1, "daily", time.UnixMilli(start+300000)) },
	} {
		value, err := read()
		if err != nil || !reflect.DeepEqual(value.Candles, before.Candles) || !*value.Metadata.IsLastCandleClosed {
			t.Fatal("closed candle changed at handoff", value, err)
		}
	}
	// Real HTTP observes the current day's cache-only point for both chart shapes.
	const livePrice int64 = 9007199254740993
	write(time.Now().UTC().Add(-time.Millisecond), livePrice, "live-http")
	router := chi.NewRouter()
	history.RegisterRoutes(router, history.Handler{Query: q}, []byte("chart-history-key"), "pricing-test", time.Second)
	for _, prefix := range []string{"/admin/assets/1/charts/", "/admin/providers/1/symbols/1/charts/"} {
		for _, shape := range []string{"line", "candles"} {
			r := httptest.NewRequest("GET", prefix+shape+"?type=yearly", nil)
			r.Header.Set("Authorization", "Bearer "+token(t, auth.Read))
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			var response struct {
				Data []struct {
					Value    *int64 `json:"value"`
					Close    *int64 `json:"close"`
					IsClosed bool   `json:"is_closed"`
				} `json:"data"`
				Meta history.Metadata `json:"meta"`
			}
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response.Data) != 1 {
				t.Fatal("HTTP omitted cache-only candle", shape, w.Code, w.Body.String())
			}
			point, meta := response.Data[0], response.Meta
			if point.IsClosed || meta.IsLastCandleClosed == nil || *meta.IsLastCandleClosed || meta.PointCount != 1 || *meta.Close != livePrice ||
				(shape == "line" && (point.Value == nil || *point.Value != livePrice)) ||
				(shape == "candles" && (point.Close == nil || *point.Close != livePrice)) {
				t.Fatal("live HTTP precision/finality/metadata changed", w.Body.String())
			}
		}
	}
}
