//go:build integration

package prices_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/app/services"
	assetstore "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/infra/postgres"
	calculatorservices "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	publicprices "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/public"
	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
	"github.com/PapilioVPN/price-api/internal/shared/money"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestPublicPricesReadOnlyFinalAmountsByCode(t *testing.T) {
	cacheURL, err := url.Parse(os.Getenv("TEST_PRICE_REDIS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	cacheURL.Path = "/2"
	t.Setenv("TEST_PRICE_REDIS_URL", cacheURL.String())
	ctx, client, counter := testutil.Redis(t)
	store := pricestore.Repository{Client: client}
	_, pool, sqlCount := testutil.Postgres(t)
	catalog := services.Catalog{Repository: assetstore.Repository{DB: pool}}
	router := chi.NewRouter()
	publicprices.RegisterRoutes(router, publicprices.Single{Query: calculatorservices.PublicSingle{Catalog: catalog, Prices: store}}, publicprices.Collection{Query: calculatorservices.PublicCollection{Catalog: catalog, Prices: store}}, time.Second)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	prefix := uuid.NewString()
	codes := make([]string, 101)
	values := make([]domain.Result, 101)
	price, buy := int64(9007199254740993), int64(1)
	for i := range codes {
		codes[i] = fmt.Sprintf("%s-%d", prefix, i)
		values[i] = domain.Result{RunID: "public-price", AssetID: int64(i + 1), AssetCode: codes[i], Status: domain.StatusSuccess, Amounts: money.Amounts{Price: &price, BuyPrice: &buy, SellPrice: &buy, Fee: &buy}}
	}
	codes[0] = prefix + "/طلای%2F"
	values[0].AssetCode = codes[0]
	values[100].Amounts.Price = nil
	if _, err := pool.Exec(ctx, "INSERT INTO assets(id,title,code,is_hidden) SELECT ord,'Asset',code,ord=100 FROM unnest($1::text[]) WITH ORDINALITY AS v(code,ord)", codes); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveMany(ctx, values); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		client.HDel(context.Background(), "assets:price", codes...)
		client.HDel(context.Background(), "pricing:calculator:runs", codes...)
	})
	if err := store.Save(ctx, domain.Result{RunID: "unavailable", AssetID: 1, AssetCode: codes[0], Status: domain.StatusUnavailable, Error: &domain.Failure{Kind: "unavailable", Message: "No input"}}); err != nil {
		t.Fatal(err)
	}
	counter.Reset()
	sqlCount.Count.Store(0)
	w := get("/assets/" + url.PathEscape(codes[0]) + "/price")
	var one httpresponse.Response[publicprices.Price, struct{}]
	if err := json.Unmarshal(w.Body.Bytes(), &one); err != nil || w.Code != 200 || !one.Success || one.Data.Code != codes[0] || one.Data.Price != price || counter.Single.Load() != 1 || counter.Pipelines.Load() != 0 || sqlCount.Count.Load() != 1 {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	var wire struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &wire); err != nil || len(wire.Data) != 2 || string(wire.Data["price"]) != "9007199254740993" {
		t.Fatal("public price exposed diagnostics or lost precision", w.Body.String(), err)
	}
	counter.Reset()
	sqlCount.Count.Store(0)
	w = get("/assets/prices")
	var all httpresponse.Response[map[string]int64, struct{}]
	if err := json.Unmarshal(w.Body.Bytes(), &all); err != nil || w.Code != 200 || !all.Success || counter.Single.Load() != 1 || counter.Pipelines.Load() != 0 || counter.Transactions.Load() != 0 || sqlCount.Count.Load() != 1 {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	for _, code := range codes[:99] {
		if all.Data[code] != price {
			t.Fatal("all prices omitted a code", code)
		}
	}
	if _, ok := all.Data[codes[99]]; ok {
		t.Fatal("hidden cached price leaked")
	}
	if _, ok := all.Data[codes[100]]; ok {
		t.Fatal("missing final price was fabricated")
	}
	for _, code := range []string{prefix + "-missing", codes[99], codes[100]} {
		w = get("/assets/" + url.PathEscape(code) + "/price")
		if w.Code != 404 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("runtime response can be cached by HTTP")
	}
}
