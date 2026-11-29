//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	calculatorprices "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/prices"
	view "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/prices/representation"
	pricestore "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/redis"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/calculation"
	"github.com/PapilioVPN/price-api/internal/shared/money"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestDerivationUsesExistingCacheProtocolForSingleAndCollectionResults(t *testing.T) {
	ctx, client, counter := testutil.Redis(t)
	store := pricestore.Repository{Client: client}
	prefix := uuid.NewString()
	codes := make([]string, 0, 200)
	sources := make([]pricedomain.Result, 100)
	sourceCodes, targets := make([]string, 100), make([]string, 100)
	for i := range sources {
		sources[i] = source()
		sourceCodes[i], targets[i] = fmt.Sprintf("%s-s-%d", prefix, i), fmt.Sprintf("%s-d-%d", prefix, i)
		sources[i].AssetCode, sources[i].AssetID = sourceCodes[i], int64(i+1)
		codes = append(codes, sourceCodes[i], targets[i])
	}
	t.Cleanup(func() {
		for _, key := range []string{"assets:price", "pricing:calculator:runs"} {
			if err := client.HDel(context.Background(), key, codes...).Err(); err != nil {
				t.Error(err)
			}
		}
	})
	if err := store.SaveMany(ctx, sources); err != nil {
		t.Fatal(err)
	}
	// A real scalar cache read supplies the pure calculation, and the existing
	// scalar writer retains the derived result without an additional Redis model.
	counter.Reset()
	base, err := store.GetPrice(ctx, sourceCodes[0])
	if err != nil || base == nil {
		t.Fatal("read cached source", err)
	}
	cfg := configuration()
	cfg.Configuration.AssetCode, cfg.Configuration.SourceAssetCode = targets[0], sourceCodes[0]
	first := calculation.Calculate("scalar", time.Unix(10, 0).UTC(), cfg, base)
	if err := store.Save(ctx, first); err != nil {
		t.Fatal(err)
	}
	if counter.Single.Load() != 1 || counter.Pipelines.Load() != 1 || counter.Transactions.Load() != 1 {
		t.Fatal("scalar cache path changed", counter)
	}
	if got, err := store.GetPrice(ctx, targets[0]); err != nil || !reflect.DeepEqual(got, &first) {
		t.Fatal("complete scalar trace round trip", got, err)
	}
	for _, size := range []int{1, 10, 100} {
		counter.Reset()
		inputs, err := store.GetPrices(ctx, sourceCodes[:size])
		if err != nil || len(inputs) != size {
			t.Fatal("read source set", len(inputs), err)
		}
		results := make([]pricedomain.Result, size)
		for i := range results {
			cfg := configuration()
			cfg.AssetID = int64(i + 101)
			cfg.Configuration.AssetCode, cfg.Configuration.SourceAssetCode = targets[i], sourceCodes[i]
			base := inputs[sourceCodes[i]]
			results[i] = calculation.Calculate("collection", time.Unix(11, 0).UTC(), cfg, &base)
		}
		if err := store.SaveMany(ctx, results); err != nil {
			t.Fatal(err)
		}
		if counter.Single.Load() != 1 || counter.Pipelines.Load() != 1 || counter.Transactions.Load() != 1 {
			t.Fatalf("dispatches grew with size %d: singles=%d pipelines=%d transactions=%d", size, counter.Single.Load(), counter.Pipelines.Load(), counter.Transactions.Load())
		}
		got, err := store.GetPrices(ctx, targets[:size])
		if err != nil || len(got) != size {
			t.Fatal("read derived set", len(got), err)
		}
		for _, result := range results {
			if !reflect.DeepEqual(got[result.AssetCode], result) {
				t.Fatal("collection trace changed", result.AssetCode)
			}
		}
	}
	previous, err := store.GetPrice(ctx, targets[0])
	if err != nil {
		t.Fatal(err)
	}
	cfg.AssetID = 101
	failed := calculation.Calculate("unavailable", time.Unix(12, 0).UTC(), cfg, nil)
	if err := store.Save(ctx, failed); err != nil {
		t.Fatal(err)
	}
	if got, err := store.GetPrice(ctx, targets[0]); err != nil || !reflect.DeepEqual(got, previous) {
		t.Fatal("unavailable calculation replaced successful price", got, err)
	}
	if got, err := store.GetLatestRun(ctx, targets[0]); err != nil || !reflect.DeepEqual(got, &failed) {
		t.Fatal("latest attempt lost derivation diagnostics", got, err)
	}
	for _, key := range []string{"assets:price", "pricing:calculator:runs"} {
		if ttl, err := client.TTL(ctx, key).Result(); err != nil || ttl != -1 {
			t.Fatal("price or attempt acquired expiry", ttl, err)
		}
	}
}

func TestDerivationTraceIsAvailableThroughExistingPriceHTTPReads(t *testing.T) {
	ctx, client, counter := testutil.Redis(t)
	store := pricestore.Repository{Client: client}
	prefix := uuid.NewString()
	base, cfg := source(), configuration()
	base.AssetCode = prefix + "-base"
	cfg.Configuration.AssetCode, cfg.Configuration.SourceAssetCode = prefix+"-derived", base.AssetCode
	first := calculation.Calculate("derived", time.Unix(10, 0).UTC(), cfg, &base)
	t.Cleanup(func() {
		for _, key := range []string{"assets:price", "pricing:calculator:runs"} {
			if err := client.HDel(context.Background(), key, first.AssetCode).Err(); err != nil {
				t.Error(err)
			}
		}
	})
	if err := store.Save(ctx, first); err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	const key, scope = "derivation-result-http-key", "derived-pricing"
	calculatorprices.RegisterRoutes(router, calculatorprices.Single{Store: store}, calculatorprices.Collection{Store: store, MaxBatchSize: 100}, []byte(key), scope, time.Second)
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "1", "aud": "admin", "type": "access", "jti": "derived-cache-read",
		"iat": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(time.Minute).Unix(),
		"data": map[string]any{"scopes": map[string]uint64{scope: 1}},
	}).SignedString([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []string{"price", "pricing/latest-run"} {
		counter.Reset()
		r := httptest.NewRequest("GET", "/admin/assets/codes/"+url.PathEscape(first.AssetCode)+"/"+endpoint, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		var envelope struct {
			Data view.Result `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil || w.Code != 200 {
			t.Fatal("cached derivation read", w.Code, w.Body.String(), err)
		}
		trace := envelope.Data.Derivation
		if trace == nil || trace.Source == nil || trace.Source.RunID != base.RunID || trace.Source.Fee == nil || *trace.Source.Fee != -1000 ||
			trace.Configuration.Multiplier != cfg.Configuration.Multiplier || trace.Configuration.RoundingIncrement != 1000 ||
			string(trace.Source.Decisions[0].Quote.Fields.Price.Raw) != "10000000.99" ||
			envelope.Data.Price == nil || *envelope.Data.Price != 43318000 || strings.Contains(w.Body.String(), `"SourceAssetCode"`) {
			t.Fatal("explicit derivation JSON lost original trace", w.Body.String())
		}
		if counter.Single.Load() != 1 || counter.Pipelines.Load() != 0 || counter.Transactions.Load() != 0 {
			t.Fatal("HTTP read recalculated or wrote a price")
		}
	}
	// Plain source prices keep their previous representation without a null trace.
	encoded, err := json.Marshal(view.ResultOf(base))
	if err != nil || strings.Contains(string(encoded), `"derivation"`) || !reflect.DeepEqual(first.Amounts, money.Amounts{Price: new(int64(43318000)), BuyPrice: new(int64(0)), SellPrice: new(int64(51982000)), Fee: new(int64(-4000))}) {
		t.Fatal("plain price wire contract or derived amounts changed", string(encoded), err)
	}
}
