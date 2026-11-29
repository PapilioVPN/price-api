//go:build integration

package prices_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	calculatorprices "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/prices"
	view "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/prices/representation"
	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	conversiondomain "github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	"github.com/PapilioVPN/price-api/internal/shared/money"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

// These handlers are intentionally assembled with a real cache and without SQL,
// queues or calculation pipelines: GET has no path to any of those operations.
func TestCachedAssetPricesAndAttempts(t *testing.T) {
	// All-cache reads need their own native logical database so another
	// package's corruption tests cannot become inputs to this request.
	cacheURL, err := url.Parse(os.Getenv("TEST_PRICE_REDIS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	cacheURL.Path = "/2"
	t.Setenv("TEST_PRICE_REDIS_URL", cacheURL.String())
	ctx, client, counter := testutil.Redis(t)
	store := pricestore.Repository{Client: client}
	router := chi.NewRouter()
	calculatorprices.RegisterRoutes(router, calculatorprices.Single{Store: store}, calculatorprices.Collection{Store: store, MaxBatchSize: 100}, []byte(signingKey), pricingScope, time.Second)
	get := func(path string, mask uint64) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if mask != 0 {
			r.Header.Set("Authorization", "Bearer "+token(t, pricingScope, mask))
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	prefix := uuid.NewString()
	codes := make([]string, 123)
	results := make([]domain.Result, len(codes))
	price, buy, fee := int64(9007199254740993), int64(0), int64(-1)
	for i := range codes {
		codes[i] = fmt.Sprintf("%s-%03d", prefix, i)
		results[i] = domain.Result{RunID: "successful", AssetID: int64(i + 1), AssetCode: codes[i], Status: domain.StatusSuccess, Currency: "rial", Aggregation: "mean", Amounts: money.Amounts{Price: &price, BuyPrice: &buy, Fee: &fee}, GroupPriorities: []settingsdomain.GroupPriority{{GroupCode: "global", Priority: 0}}}
	}
	codes[0] = prefix + "/ط%2F"
	results[0].AssetCode = codes[0]
	results[0].Decisions = []domain.QuoteDecision{{Reason: domain.ReasonSelected, Quote: enginedomain.Quote{SymbolCode: "OUNCE", Fields: enginedomain.Fields{Price: &enginedomain.FieldResult{Value: &price, Raw: json.RawMessage(`9007199254740993`), Status: enginedomain.FieldAvailable}}},
		ConversionPolicy: &conversiondomain.Conversion{Multiplier: "0.750", Divisor: "31.1034768", ExchangeRateCode: "USD"},
		Conversion:       &conversiondomain.ConvertedAmounts{Amounts: money.Amounts{Price: &price}, Input: conversiondomain.ConversionInput{Amounts: money.Amounts{BuyPrice: &buy}}, Trace: conversiondomain.ConversionTrace{Multiplier: "0.750", Divisor: "31.1034768", ExchangeRate: &conversiondomain.ExchangeRate{AssetCode: "USD", Price: 100000}, RoundingIncrement: 1}}}}
	if err := store.SaveMany(ctx, results); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, key := range []string{"assets:price", "pricing:calculator:runs"} {
			if err := client.HDel(context.Background(), key, codes...).Err(); err != nil {
				t.Error(err)
			}
		}
	})
	failed := domain.Result{RunID: "failed", AssetID: 1, AssetCode: codes[0], Status: domain.StatusUnavailable, Currency: "rial", Error: &domain.Failure{Kind: "unavailable", Message: "No valid input"}}
	if err := store.Save(ctx, failed); err != nil {
		t.Fatal(err)
	}
	scalar := "/admin/assets/codes/" + url.PathEscape(codes[0]) + "/price"
	counter.Reset()
	for _, tc := range []struct {
		mask   uint64
		status int
	}{{0, 401}, {2, 403}} {
		w := get(scalar, tc.mask)
		if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("permission: %d %s", w.Code, w.Body.String())
		}
	}
	if counter.Single.Load() != 0 || counter.Pipelines.Load() != 0 {
		t.Fatal("denied reads touched storage")
	}
	w := get(scalar, 1)
	var one struct {
		Data view.Result `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &one); err != nil || w.Code != 200 {
		t.Fatalf("price: %d %s %v", w.Code, w.Body.String(), err)
	}
	if one.Data.RunID != "successful" || one.Data.Amounts.Price == nil || *one.Data.Amounts.Price != price || one.Data.Amounts.BuyPrice == nil || *one.Data.Amounts.BuyPrice != 0 || one.Data.Amounts.SellPrice != nil || one.Data.Amounts.Fee == nil || *one.Data.Amounts.Fee != -1 {
		t.Fatalf("lost cached amounts: %+v", one.Data)
	}
	var wire struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	if string(wire.Data["price"]) != "9007199254740993" || wire.Data["amounts"] != nil {
		t.Fatal("final price amounts must be top-level fields")
	}
	decision := one.Data.Decisions[0]
	if decision.Conversion.Trace.ExchangeRate.Price != 100000 || decision.ConversionPolicy.Divisor != "31.1034768" || string(decision.Quote.Fields.Price.Raw) != "9007199254740993" || one.Data.GroupPriorities[0].GroupCode != "global" || strings.Contains(w.Body.String(), `"GroupCode"`) {
		t.Fatal("incomplete or accidental trace JSON")
	}
	if counter.Single.Load() != 1 || counter.Pipelines.Load() != 0 || counter.Transactions.Load() != 0 {
		t.Fatal("scalar price must use HGET only")
	}
	w = get("/admin/assets/codes/"+url.PathEscape(codes[0])+"/pricing/latest-run", 1)
	if err := json.Unmarshal(w.Body.Bytes(), &one); err != nil || w.Code != 200 || one.Data.RunID != "failed" || one.Data.Amounts.Price != nil || one.Data.Error == nil {
		t.Fatalf("attempt: %d %s %v", w.Code, w.Body.String(), err)
	}
	for _, n := range []int{1, 10, 100} {
		query := url.Values{}
		for _, code := range codes[:n] {
			query.Add("codes", code)
		}
		for _, suffix := range []string{"prices", "pricing/latest-runs"} {
			counter.Reset()
			w = get("/admin/assets/batch/"+suffix+"?"+query.Encode(), 1)
			var many struct {
				Data map[string]view.Result `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &many); err != nil || w.Code != 200 || len(many.Data) != n {
				t.Fatalf("set %d: %d %s %v", n, w.Code, w.Body.String(), err)
			}
			if counter.Single.Load() != 1 || counter.Pipelines.Load() != 0 {
				t.Fatal("set round trips grew with members")
			}
		}
	}
	for _, suffix := range []string{"prices", "pricing/latest-runs"} {
		counter.Reset()
		w = get("/admin/assets/"+suffix, 1)
		var all struct {
			Data map[string]view.Result `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &all); err != nil || w.Code != 200 {
			t.Fatalf("all: %d %s %v", w.Code, w.Body.String(), err)
		}
		for _, code := range codes {
			if _, ok := all.Data[code]; !ok {
				t.Fatalf("all omitted %s", code)
			}
		}
		if counter.Single.Load() != 1 || counter.Pipelines.Load() != 0 {
			t.Fatal("all must use HGETALL")
		}
	}
	counter.Reset()
	for _, path := range []string{"/admin/assets/batch/prices", "/admin/assets/batch/prices?codes=", "/admin/assets/batch/prices?codes=" + strings.Repeat("x", 56), "/admin/assets/batch/prices?" + strings.Repeat("codes=a&", 101)} {
		if w := get(path, 1); w.Code != 400 {
			t.Fatalf("invalid set: %d", w.Code)
		}
	}
	if counter.Single.Load() != 0 {
		t.Fatal("invalid sets reached Redis")
	}
	if w := get("/admin/assets/codes/"+prefix+"-missing/price", 1); w.Code != 404 {
		t.Fatal("missing price must be 404")
	}
	if w := get("/admin/assets/batch/prices?codes="+prefix+"-missing", 1); w.Code != 200 || !strings.Contains(w.Body.String(), `"data":{}`) {
		t.Fatalf("missing batch: %s", w.Body.String())
	}
	for _, deadline := range []bool{false, true} {
		var requestContext context.Context
		var cancel context.CancelFunc
		if deadline {
			requestContext, cancel = context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		} else {
			requestContext, cancel = context.WithCancel(context.Background())
			cancel()
		}
		r := httptest.NewRequest("GET", scalar, nil).WithContext(requestContext)
		r.Header.Set("Authorization", "Bearer "+token(t, pricingScope, 1))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		cancel()
		if deadline && w.Code != 504 {
			t.Fatalf("deadline lost: %d %s", w.Code, w.Body.String())
		}
		if !deadline && w.Body.Len() != 0 {
			t.Fatalf("canceled read wrote a response: %s", w.Body.String())
		}
	}
	broken := redis.NewClient(client.Options())
	_ = broken.Close()
	failedRouter := chi.NewRouter()
	calculatorprices.RegisterRoutes(failedRouter, calculatorprices.Single{Store: pricestore.Repository{Client: broken}}, calculatorprices.Collection{Store: store, MaxBatchSize: 100}, []byte(signingKey), pricingScope, time.Second)
	r := httptest.NewRequest("GET", scalar, nil)
	r.Header.Set("Authorization", "Bearer "+token(t, pricingScope, 1))
	w = httptest.NewRecorder()
	failedRouter.ServeHTTP(w, r)
	if w.Code != 500 || strings.Contains(w.Body.String(), "redis") {
		t.Fatalf("unsafe native error: %d %s", w.Code, w.Body.String())
	}
}
