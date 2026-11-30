//go:build integration

package history_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/httpapi/history"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/postgres"
	chartredis "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/infra/redis"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/money"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestNativeChartHTTPReads(t *testing.T) {
	ctx, pool, sqlCount := testutil.Postgres(t)
	_, cache, redisCount := testutil.Redis(t)
	code := "chart-" + uuid.NewString()
	_, err := pool.Exec(ctx, `INSERT INTO assets (id,title,code) VALUES (1,'Gold',$1),(2,'Empty','empty');
`, code)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO source_groups(id,title,code) VALUES(1,'Market','market');
INSERT INTO providers(id,group_id,title,code) VALUES(1,1,'Provider','provider');
INSERT INTO symbols(id,asset_id,title,code,currency) VALUES(1,1,'Ounce','ounce','usd');`)
	if err != nil {
		t.Fatal(err)
	}
	prices := pricestore.Repository{Client: cache}
	price := int64(9007199254740995)
	if err := prices.Save(ctx, pricedomain.Result{RunID: "stored-price", AssetID: 1, AssetCode: code, Status: pricedomain.StatusSuccess, Currency: "rial", Amounts: money.Amounts{Price: &price}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cache.HDel(context.Background(), "assets:price", code)
		cache.HDel(context.Background(), "pricing:calculator:runs", code)
	})
	store := postgres.Repository{DB: pool}
	base := time.Now().UTC().Truncate(5 * time.Minute).Add(-24*time.Hour + 5*time.Minute).UnixMilli()
	for i, c := range []domain.Candle{
		{Timestamp: base - 360000, IntervalSeconds: 60, Open: 80, High: 80, Low: 80, Close: 80, FirstSampleAt: base - 359000, LastSampleAt: base - 301000},
		{Timestamp: base, IntervalSeconds: 60, Open: 100, High: 150, Low: 90, Close: 110, FirstSampleAt: base + 1, LastSampleAt: base + 50000},
		{Timestamp: base + 60000, IntervalSeconds: 60, Open: 120, High: 140, Low: 85, Close: 130, FirstSampleAt: base + 60001, LastSampleAt: base + 110000},
		{Timestamp: base + 600000, IntervalSeconds: 60, Open: 90, High: 100, Low: 70, Close: 80, FirstSampleAt: base + 600001, LastSampleAt: base + 650000},
		{Timestamp: base + 2*24*60*60000, IntervalSeconds: 60, Open: 999, High: 999, Low: 999, Close: 999, FirstSampleAt: base + 900001, LastSampleAt: base + 950000},
	} {
		if err := store.SaveAsset(ctx, domain.AssetCandle{AssetID: 1, Candle: c}); err != nil {
			t.Fatal(i, err)
		}
		if err := store.SaveSource(ctx, domain.SourceCandle{ProviderID: 1, SymbolID: 1, Candle: c}); err != nil {
			t.Fatal(i, err)
		}
	}
	router := chi.NewRouter()
	query := services.Reads{Store: store, Prices: prices, Pending: &chartredis.Buffer{Client: cache, Key: "chart-read-" + code, ScanCount: 1000}, BaseInterval: time.Minute, MaxReadCandles: 600000, Periods: map[string]services.Period{
		"daily":       {Span: 24 * time.Hour, Interval: 5 * time.Minute},
		"weekly":      {Span: 7 * 24 * time.Hour, Interval: 30 * time.Minute},
		"monthly":     {Span: 30 * 24 * time.Hour, Interval: 2 * time.Hour},
		"six_monthly": {Span: 180 * 24 * time.Hour, Interval: 12 * time.Hour},
		"yearly":      {Span: 365 * 24 * time.Hour, Interval: 24 * time.Hour},
	}}
	history.RegisterRoutes(router, history.Handler{Query: query}, []byte("chart-history-key"), "pricing-test", time.Second)
	get := func(path string, mask uint64) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		if mask != 0 {
			r.Header.Set("Authorization", "Bearer "+token(t, mask))
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	suffix := "?type=daily"
	for _, prefix := range []string{"/admin/assets/1/charts/", "/admin/providers/1/symbols/1/charts/"} {
		sqlCount.Count.Store(0)
		redisCount.Reset()
		for _, mask := range []uint64{0, auth.Create} {
			want := 401
			if mask != 0 {
				want = 403
			}
			if w := get(prefix+"candles"+suffix, mask); w.Code != want {
				t.Fatal(w.Code, w.Body.String())
			}
		}
		if sqlCount.Count.Load() != 0 || redisCount.Single.Load() != 0 {
			t.Fatal("unauthorized read touched storage")
		}
		w := get(prefix+"candles"+suffix, auth.Read)
		var candle history.Candles
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &candle) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		if sqlCount.Count.Load() != 3 {
			t.Fatal("chart read count", sqlCount.Count.Load())
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("missing private cache header", w.Header())
		}
		v := candle
		if len(v.Data) != 2 || v.Data[0].Open != 100 || v.Data[0].High != 150 || v.Data[0].Low != 85 || v.Data[0].Close != 130 || !v.Data[0].IsClosed {
			t.Fatal("bad candles", v)
		}
		m := v.Meta
		if m.PointCount != 2 || m.Type != "daily" || m.IntervalSeconds == nil || *m.IntervalSeconds != 300 || m.From != (m.To-24*60*60000)/300000*300000 || m.To < time.Now().Add(-time.Minute).UnixMilli() || m.To > time.Now().UnixMilli() || *m.Open != 100 || *m.High != 150 || *m.Low != 70 || *m.Close != 80 || *m.PreviousClose != 80 || *m.ChangeBPS != 0 || *m.LastSampleAt != base+650000 {
			t.Fatal("wrong full-range metadata", m)
		}
		currency := "rial"
		if strings.Contains(prefix, "providers") {
			currency = "usd"
		}
		if m.Currency == nil || string(*m.Currency) != currency {
			t.Fatal("series currency", m.Currency)
		}
		w = get(prefix+"line"+suffix, auth.Read)
		var line history.Line
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &line) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		if len(line.Data) != 2 || line.Data[0].Value != 130 || line.Data[1].Value != 80 {
			t.Fatal("line does not project closes", line)
		}
		// The server clock advances between HTTP requests; all other metadata agrees.
		if line.Meta.From != (line.Meta.To-24*60*60000)/300000*300000 {
			t.Fatal("line window", line.Meta)
		}
		line.Meta.From = v.Meta.From
		line.Meta.To = v.Meta.To
		if a, _ := json.Marshal(v.Meta); string(a) != mustJSON(t, line.Meta) {
			t.Fatal("line and candles disagree on metadata")
		}
	}
	for _, kind := range []string{"daily", "weekly", "monthly", "six_monthly", "yearly"} {
		for _, prefix := range []string{"/admin/assets/1/charts/", "/admin/providers/1/symbols/1/charts/"} {
			for _, shape := range []string{"candles", "line"} {
				w := get(prefix+shape+"?type="+kind, auth.Read)
				var result struct {
					Meta history.Metadata `json:"meta"`
				}
				if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Meta.Type != kind || result.Meta.IntervalSeconds == nil || *result.Meta.IntervalSeconds != int64(query.Periods[kind].Interval/time.Second) {
					t.Fatal("named chart type failed", kind, shape, w.Code, w.Body.String())
				}
			}
		}
	}
	for _, path := range []string{
		"/admin/assets/999/charts/line" + suffix,
		"/admin/providers/999/symbols/1/charts/line" + suffix,
		"/admin/providers/1/symbols/999/charts/line" + suffix,
	} {
		if w := get(path, auth.Read); w.Code != 404 {
			t.Fatal("missing owner", w.Code, w.Body.String())
		}
	}
	w := get("/admin/assets/2/charts/candles"+suffix, auth.Read)
	var empty history.Candles
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &empty) != nil || empty.Data == nil || len(empty.Data) != 0 || empty.Meta.Open != nil || empty.Meta.Currency != nil || empty.Meta.IsLastCandleClosed != nil {
		t.Fatal("empty chart invented data", w.Body.String())
	}
	for _, invalid := range []string{
		"", "?type=", "?type=unknown", "?type=Daily", "?type=daily&type=weekly", "?from=0&to=60000",
		"?type=daily&from=0", "?type=daily&to=60000", "?type=daily&interval_seconds=300", "?type=daily&limit=1",
		"?type=daily&broken=%", "?type=daily;to=0",
	} {
		sqlCount.Count.Store(0)
		redisCount.Reset()
		w := get("/admin/assets/1/charts/candles"+invalid, auth.Read)
		if w.Code != 400 || sqlCount.Count.Load() != 0 || redisCount.Single.Load() != 0 {
			t.Fatal("invalid request touched storage", invalid, w.Code, w.Body.String())
		}
	}
	for _, n := range []int{1, 10, 100} {
		if _, err := pool.Exec(ctx, "DELETE FROM asset_candles WHERE asset_id=1 AND timestamp >= $1", base); err != nil {
			t.Fatal(err)
		}
		var values []domain.AssetCandle
		for i := 0; i < n; i++ {
			c := domain.Candle{Timestamp: base + int64(i)*300000, IntervalSeconds: 60, Open: price, High: price, Low: price, Close: price, FirstSampleAt: base + int64(i)*300000 + 1, LastSampleAt: base + int64(i)*300000 + 2}
			values = append(values, domain.AssetCandle{AssetID: 1, Candle: c})
		}
		if err := store.SaveAssets(ctx, values); err != nil {
			t.Fatal(err)
		}
		sqlCount.Count.Store(0)
		redisCount.Reset()
		w := get("/admin/assets/1/charts/candles?type=daily", auth.Read)
		var value history.Candles
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &value) != nil || len(value.Data) != n || value.Data[0].Close != price || sqlCount.Count.Load() != 3 || redisCount.Single.Load() != 2 || redisCount.Pipelines.Load() != 0 {
			t.Fatal("N+1/precision/read-only regression", n, w.Code, sqlCount.Count.Load(), redisCount.Single.Load(), w.Body.String())
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	r := httptest.NewRequest("GET", "/admin/assets/1/charts/line"+suffix, nil).WithContext(cancelled)
	r.Header.Set("Authorization", "Bearer "+token(t, auth.Read))
	w = httptest.NewRecorder()
	router.ServeHTTP(w, r)
	if w.Body.Len() != 0 {
		t.Fatal("wrote cancelled response", w.Body.String())
	}
	expired, stop := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer stop()
	r = httptest.NewRequest("GET", "/admin/assets/1/charts/line"+suffix, nil).WithContext(expired)
	r.Header.Set("Authorization", "Bearer "+token(t, auth.Read))
	w = httptest.NewRecorder()
	router.ServeHTTP(w, r)
	if w.Code != 504 {
		t.Fatal("deadline lost", w.Code, w.Body.String())
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("chart retained SQL connection")
	}
	if _, err := pool.Exec(ctx, "DROP TABLE asset_candles"); err != nil {
		t.Fatal(err)
	}
	w = get("/admin/assets/1/charts/candles"+suffix, auth.Read)
	if w.Code != 500 || strings.Contains(w.Body.String(), "asset_candles") {
		t.Fatal("storage failure leaked", w.Code, w.Body.String())
	}
}

func token(t *testing.T, mask uint64) string {
	t.Helper()
	value, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "1", "aud": "admin", "type": "access", "jti": "history-test", "iat": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(time.Hour).Unix(), "data": map[string]any{"scopes": map[string]uint64{"pricing-test": mask}}}).SignedString([]byte("chart-history-key"))
	if err != nil {
		t.Fatal(err)
	}
	return value
}
func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
