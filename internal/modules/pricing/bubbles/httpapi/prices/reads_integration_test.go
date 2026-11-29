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

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	bubbleprices "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/httpapi/prices"
	bubblestore "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/redis"
	calculatordomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/PapilioVPN/price-api/internal/shared/money"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestCachedBubblePricesAndAttempts(t *testing.T) {
	// All-cache reads need their own native logical database so another
	// package's corruption tests cannot become inputs to this request.
	cacheURL, err := url.Parse(os.Getenv("TEST_PRICE_REDIS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	cacheURL.Path = "/3"
	t.Setenv("TEST_PRICE_REDIS_URL", cacheURL.String())
	ctx, client, counter := testutil.Redis(t)
	store := bubblestore.Repository{Client: client}
	router := chi.NewRouter()
	bubbleprices.RegisterRoutes(router, bubbleprices.Single{Store: store}, bubbleprices.Collection{Store: store, MaxBatchSize: 100}, []byte(signingKey), scope, time.Second)
	get := func(path string, mask uint64) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if mask != 0 {
			r.Header.Set("Authorization", "Bearer "+token(t, scope, mask))
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	prefix := uuid.NewString()
	codes := make([]string, 123)
	values := make([]domain.Result, len(codes))
	price, zero := int64(-9007199254740993), int64(0)
	for i := range codes {
		codes[i] = fmt.Sprintf("%s-%03d", prefix, i)
		values[i] = domain.Result{RunID: "successful", BubbleCode: codes[i], Status: domain.StatusSuccess, Currency: "rial", Price: &price,
			Asset:     &calculatordomain.Result{AssetCode: codes[i], Amounts: money.Amounts{Price: &zero, BuyPrice: &zero}},
			Reference: &calculatordomain.Result{Amounts: money.Amounts{Fee: &zero}}, Settings: domain.Settings{BubbleCode: codes[i], SymbolCodes: []string{"OUNCE"}, Aggregation: "mean"}}
	}
	codes[0] = prefix + "/ط%2F"
	values[0].BubbleCode = codes[0]
	if err := store.SaveMany(ctx, values); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, key := range []string{"bubbles:price", "pricing:bubbles:runs"} {
			if err := client.HDel(context.Background(), key, codes...).Err(); err != nil {
				t.Error(err)
			}
		}
	})
	if err := store.Save(ctx, domain.Result{RunID: "failed", BubbleCode: codes[0], Status: domain.StatusUnavailable, Error: &domain.Failure{Kind: "asset_unavailable", Message: "No cached asset price"}}); err != nil {
		t.Fatal(err)
	}
	scalar := "/admin/bubbles/codes/" + url.PathEscape(codes[0]) + "/price"
	counter.Reset()
	for _, tc := range []struct {
		mask   uint64
		status int
	}{{0, 401}, {2, 403}} {
		w := get(scalar, tc.mask)
		if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("scope: %d", w.Code)
		}
	}
	if counter.Single.Load() != 0 || counter.Pipelines.Load() != 0 {
		t.Fatal("denied read touched Redis")
	}
	w := get(scalar, 1)
	var one struct {
		Data bubbleprices.Response `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &one); err != nil || w.Code != 200 || one.Data.Price == nil || *one.Data.Price != price || one.Data.RunID != "successful" {
		t.Fatalf("price: %d %s %v", w.Code, w.Body.String(), err)
	}
	if one.Data.Asset.Amounts.BuyPrice == nil || *one.Data.Asset.Amounts.BuyPrice != 0 || one.Data.Asset.Amounts.SellPrice != nil || one.Data.Reference.Amounts.Fee == nil || one.Data.Settings.SymbolCodes[0] != "OUNCE" || strings.Contains(w.Body.String(), `"BuyPrice"`) {
		t.Fatal("lost bubble calculation inputs")
	}
	if counter.Single.Load() != 1 || counter.Pipelines.Load() != 0 {
		t.Fatal("scalar must use HGET")
	}
	w = get("/admin/bubbles/codes/"+url.PathEscape(codes[0])+"/pricing/latest-run", 1)
	if err := json.Unmarshal(w.Body.Bytes(), &one); err != nil || w.Code != 200 || one.Data.RunID != "failed" || one.Data.Price != nil || one.Data.Error == nil {
		t.Fatalf("attempt: %s %v", w.Body.String(), err)
	}
	for _, n := range []int{1, 10, 100} {
		query := url.Values{}
		for _, code := range codes[:n] {
			query.Add("codes", code)
		}
		for _, suffix := range []string{"prices", "pricing/latest-runs"} {
			counter.Reset()
			w = get("/admin/bubbles/batch/"+suffix+"?"+query.Encode(), 1)
			var many struct {
				Data map[string]bubbleprices.Response `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &many); err != nil || w.Code != 200 || len(many.Data) != n {
				t.Fatalf("set %d: %d %v", n, w.Code, err)
			}
			if counter.Single.Load() != 1 || counter.Pipelines.Load() != 0 {
				t.Fatal("batch must use one HMGET")
			}
		}
	}
	for _, suffix := range []string{"prices", "pricing/latest-runs"} {
		counter.Reset()
		w = get("/admin/bubbles/"+suffix, 1)
		var all struct {
			Data map[string]bubbleprices.Response `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &all); err != nil || w.Code != 200 {
			t.Fatalf("all: %d %v", w.Code, err)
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
	for _, path := range []string{"/admin/bubbles/batch/prices", "/admin/bubbles/batch/prices?codes=+", "/admin/bubbles/batch/prices?" + strings.Repeat("codes=a&", 101)} {
		if w := get(path, 1); w.Code != 400 {
			t.Fatalf("invalid set: %d", w.Code)
		}
	}
	if counter.Single.Load() != 0 {
		t.Fatal("invalid request touched Redis")
	}
	if w := get("/admin/bubbles/codes/"+prefix+"-missing/price", 1); w.Code != 404 {
		t.Fatalf("missing price: %d", w.Code)
	}
}
