//go:build integration

package history_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/commands"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/queries"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/httpapi/history"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/postgres"
	chartredis "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/redis"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/money"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestArchiveHTTPCombinesAllResolutionsAndLiveCacheThroughCompaction(t *testing.T) {
	ctx, pool, sqlCount := testutil.Postgres(t)
	_, cache, redisCount := testutil.Redis(t)
	code := uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO assets(id,title,code) VALUES(1,'Gold',$1);
 `, code); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO source_groups(id,title,code) VALUES(1,'Market','market');
 INSERT INTO providers(id,group_id,title,code) VALUES(1,1,'Provider','provider');
 INSERT INTO symbols(id,asset_id,title,code,currency) VALUES(1,1,'Gold','gold','usd');`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	start := month.AddDate(0, -60, 0)
	feb := time.Date(now.Year()-2, 2, 1, 0, 0, 0, 0, time.UTC)
	hour := month.AddDate(0, -6, 0)
	recent := now.Truncate(time.Minute).Add(-time.Minute)
	const price int64 = 9007199254740993
	makeCandle := func(at time.Time, interval, open, high, low, close int64) domain.Candle {
		ts := at.UnixMilli()
		return domain.Candle{Timestamp: ts, IntervalSeconds: interval, Open: open, High: high, Low: low, Close: close, FirstSampleAt: ts + 1, LastSampleAt: ts + 59000}
	}
	// The first candle is outside the window and supplies the reference close.
	refMonth := start.AddDate(0, -1, 0)
	candles := []domain.Candle{
		makeCandle(refMonth, int64(start.Sub(refMonth)/time.Second), price-10, price-10, price-10, price-10),
		makeCandle(start.Add(time.Minute), 60, price, price+2, price-2, price+1),
		makeCandle(feb.Add(time.Minute), 60, price+3, math.MaxInt64, price-5, price+4),
		makeCandle(feb.AddDate(0, 1, 0).Add(-time.Minute), 60, price+5, price+8, price-3, price+7),
		makeCandle(hour, 3600, price+10, price+12, price+8, price+11),
		makeCandle(recent, 60, price+15, price+20, price+13, price+16),
	}
	store := postgres.Repository{DB: pool}
	var assets []domain.AssetCandle
	var sources []domain.SourceCandle
	for _, c := range candles {
		assets = append(assets, domain.AssetCandle{AssetID: 1, Candle: c})
		sources = append(sources, domain.SourceCandle{ProviderID: 1, SymbolID: 1, Candle: c})
	}
	// Other identities and unsupported resolutions must not contaminate the series.
	decoy := makeCandle(feb, 300, 1, 1, 1, 1)
	assets = append(assets, domain.AssetCandle{AssetID: 1, Candle: decoy})
	decoy.IntervalSeconds = 60
	assets = append(assets, domain.AssetCandle{AssetID: 2, Candle: decoy})
	sources = append(sources, domain.SourceCandle{ProviderID: 1, SymbolID: 2, Candle: decoy}, domain.SourceCandle{ProviderID: 2, SymbolID: 1, Candle: decoy})
	if err := store.SaveAssets(ctx, assets); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveSources(ctx, sources); err != nil {
		t.Fatal(err)
	}
	buffer := &chartredis.Buffer{Client: cache, Key: "chart-archive-" + code, ScanCount: 1000}
	prices := pricestore.Repository{Client: cache}
	latest := price + 30
	if err := prices.Save(ctx, pricedomain.Result{RunID: code, AssetID: 1, AssetCode: code, Status: pricedomain.StatusSuccess, Currency: "rial", CalculatedAt: now, Amounts: money.Amounts{Price: &latest}}); err != nil {
		t.Fatal(err)
	}
	prepared, err := chartredis.Prepare([]domain.Observation{
		{ID: "a:1:" + code, AssetID: 1, Timestamp: now.Add(-time.Second).UnixMilli(), Price: latest},
		{ID: "s:1:1:" + code, ProviderID: 1, SymbolID: 1, Timestamp: now.Add(-time.Second).UnixMilli(), Price: latest},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cache.TxPipelined(ctx, func(p redis.Pipeliner) error { buffer.Queue(ctx, p, prepared); return nil }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cache.Del(context.Background(), buffer.Key)
		cache.HDel(context.Background(), "assets:price", code)
		cache.HDel(context.Background(), "pricing:calculator:runs", code)
	})
	q := queries.Reads{Store: store, Prices: prices, Pending: buffer, BaseInterval: time.Minute, MaxReadCandles: 600000, Periods: map[string]queries.Period{"archive": {Months: 60}, "custom": {Months: 12}}}
	router := chi.NewRouter()
	history.RegisterRoutes(router, history.Handler{Query: q}, []byte("chart-history-key"), "pricing-test", time.Second)
	get := func(prefix, shape, kind string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest("GET", prefix+shape+"?type="+kind, nil)
		request.Header.Set("Authorization", "Bearer "+token(t, auth.Read))
		sqlCount.Count.Store(0)
		redisCount.Reset()
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != 200 || sqlCount.Count.Load() != 3 || redisCount.Transactions.Load() != 0 || redisCount.Pipelines.Load() != 0 {
			t.Fatal("archive read/query count", response.Code, response.Body.String(), sqlCount.Count.Load(), redisCount.Transactions.Load(), redisCount.Pipelines.Load())
		}
		if response.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("missing private header")
		}
		return response
	}
	prefixes := []string{"/admin/assets/1/charts/", "/admin/providers/1/symbols/1/charts/"}
	before := make(map[string]history.Candles)
	for _, prefix := range prefixes {
		w := get(prefix, "candles", "archive")
		var result history.Candles
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		v := result
		m := v.Meta
		if len(v.Data) != 4 || v.Data[0].Timestamp != start.UnixMilli() || v.Data[1].Timestamp != feb.UnixMilli() || v.Data[1].Open != price+3 || v.Data[1].High != math.MaxInt64 || v.Data[1].Close != price+7 || v.Data[3].Close != latest || v.Data[3].IsClosed || !v.Data[1].IsClosed {
			t.Fatal("calendar OHLC/gaps/live data changed", v)
		}
		if m.Type != "archive" || m.From != start.UnixMilli() || m.IntervalSeconds != nil || m.IntervalMonths != 1 || m.PointCount != 4 || *m.Open != price || *m.High != math.MaxInt64 || *m.Low != price-5 || *m.Close != latest || *m.PreviousClose != price-10 || *m.Change != 40 || *m.ChangeBPS != 0 || *m.IsLastCandleClosed {
			t.Fatal("calendar metadata changed", m)
		}
		currency := "rial"
		if strings.Contains(prefix, "providers") {
			currency = "usd"
		}
		if m.Currency == nil || string(*m.Currency) != currency {
			t.Fatal("archive currency", m.Currency)
		}
		before[prefix] = v
		w = get(prefix, "line", "archive")
		var line history.Line
		if err := json.Unmarshal(w.Body.Bytes(), &line); err != nil {
			t.Fatal(err)
		}
		if len(line.Data) != len(v.Data) {
			t.Fatal("line lost monthly points")
		}
		for i, p := range line.Data {
			if p.Timestamp != v.Data[i].Timestamp || p.Value != v.Data[i].Close {
				t.Fatal("line differs from candle close", p, v.Data[i])
			}
		}
		line.Meta.To = v.Meta.To
		if !reflect.DeepEqual(line.Meta, v.Meta) {
			t.Fatal("line/candle metadata differ", line.Meta, v.Meta)
		}
		w = get(prefix, "candles", "custom")
		var shorter history.Candles
		if err := json.Unmarshal(w.Body.Bytes(), &shorter); err != nil || len(shorter.Data) != 2 || shorter.Meta.From != month.AddDate(0, -12, 0).UnixMilli() {
			t.Fatal("configured calendar span ignored", shorter, err)
		}
	}
	// Compact the same actual SQL data, then prove both HTTP projections agree.
	compact := commands.Compact{Store: store, BaseInterval: time.Minute, MinuteKeep: 30 * 24 * time.Hour, HourKeep: 365 * 24 * time.Hour, BatchSize: 100}
	if _, err := compact.Run(ctx, now); err != nil {
		t.Fatal(err)
	}
	for _, prefix := range prefixes {
		w := get(prefix, "candles", "archive")
		var result history.Candles
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		expected := before[prefix]
		result.Meta.To = expected.Meta.To
		if !reflect.DeepEqual(result, expected) {
			t.Fatal("retention changed archive response", result.Data, expected)
		}
		w = get(prefix, "line", "archive")
		var line history.Line
		if err := json.Unmarshal(w.Body.Bytes(), &line); err != nil || len(line.Data) != len(expected.Data) || line.Data[3].Value != latest {
			t.Fatal("compacted line lost live close", line, err)
		}
	}
	if cache.HLen(ctx, buffer.Key).Val() != 2 || pool.Stat().AcquiredConns() != 0 {
		t.Fatal("archive read consumed pending samples or retained SQL")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := store.GetAssetMonthlyCandles(cancelled, 1, 60, domain.Range{From: start.UnixMilli(), To: now.UnixMilli()}); !errors.Is(err, context.Canceled) {
		t.Fatal("monthly SQL ignored cancellation")
	}
	if _, err := store.GetSourceMonthlyCandles(cancelled, 1, 1, 60, domain.Range{From: start.UnixMilli(), To: now.UnixMilli()}); !errors.Is(err, context.Canceled) {
		t.Fatal("monthly source SQL ignored cancellation")
	}
}
