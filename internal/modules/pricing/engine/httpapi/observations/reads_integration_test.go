//go:build integration

package observations_test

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

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	engineobservations "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/httpapi/observations"
	view "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/httpapi/observations/representation"
	enginestore "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/redis"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func TestCachedEngineQuotesAndStates(t *testing.T) {
	// All-cache reads need their own native logical database so another
	// package's corruption tests cannot become inputs to this request.
	cacheURL, err := url.Parse(os.Getenv("TEST_PRICE_REDIS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	cacheURL.Path = "/4"
	t.Setenv("TEST_PRICE_REDIS_URL", cacheURL.String())
	ctx, client, counter := testutil.Redis(t)
	store := enginestore.Repository{Client: client}
	router := chi.NewRouter()
	const scope = "source-pricing"
	engineobservations.RegisterRoutes(router, engineobservations.Single{Store: store}, engineobservations.Collection{Store: store, MaxBatchSize: 100}, []byte(key), scope, time.Second)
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
	values := make([]domain.FetcherObservation, len(codes))
	large, zero := int64(9007199254740993), int64(0)
	flag := false
	now := time.Now().UTC()
	status := 503
	failure := &domain.Failure{Kind: domain.FailureHTTP, HTTPStatusCode: &status, Path: "$.price", Message: "Provider unavailable", ResponseContent: "sanitized excerpt"}
	for i := range codes {
		codes[i] = fmt.Sprintf("%s-%03d", prefix, i)
		if i == 0 {
			codes[i] = prefix + "/ط%2F"
		}
		code := codes[i]
		q := domain.Quote{RunID: "first", ProviderCode: "provider", GroupCode: "group", FetcherCode: code, ExtractorCode: code, SymbolCode: code, Currency: "rial", ObservedAt: now, Status: domain.ExtractorPartial,
			Fields: domain.Fields{Price: &domain.FieldResult{Value: &large, Raw: json.RawMessage(`9007199254740993`), Status: domain.FieldAvailable}, BuyPrice: &domain.FieldResult{Value: &zero, Raw: json.RawMessage(`0`), Status: domain.FieldAvailable}, Fee: &domain.FieldResult{Raw: json.RawMessage(`null`), Status: domain.FieldError, Error: failure}}, Metadata: domain.Metadata{BuyEnabled: &flag, RetryAfterSeconds: &zero}}
		values[i] = domain.FetcherObservation{Run: domain.FetcherRun{RunID: "first", ProviderCode: "provider", FetcherCode: code, FinishedAt: now, Status: domain.FetcherError, HTTPStatusCode: &status, Error: failure}, Extractors: []domain.ExtractorObservation{{Run: domain.ExtractorRun{RunID: "first", FetcherCode: code, ExtractorCode: code, SymbolCode: code, FinishedAt: now, Status: domain.ExtractorPartial, Error: failure}, Quote: q}}}
	}
	if err := store.SaveMany(ctx, values); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := client.Pipelined(context.Background(), func(pipe redis.Pipeliner) error {
			for _, code := range codes {
				pipe.Del(context.Background(), "pricing:engine:quotes:"+code, "pricing:engine:fetchers:"+code, "pricing:engine:extractors:"+code)
			}
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	})
	scalar := "/admin/symbols/codes/" + url.PathEscape(codes[0]) + "/quotes"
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
		t.Fatal("denied read touched cache")
	}
	w := get(scalar, 1)
	var quotes struct {
		Data []view.Quote `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &quotes); err != nil || w.Code != 200 || len(quotes.Data) != 1 {
		t.Fatalf("quote: %d %s %v", w.Code, w.Body.String(), err)
	}
	q := quotes.Data[0]
	if *q.Fields.Price.Value != large || string(q.Fields.Price.Raw) != "9007199254740993" || *q.Fields.BuyPrice.Value != 0 || q.Fields.SellPrice != nil || string(q.Fields.Fee.Raw) != "null" || q.Fields.Fee.Error.ResponseContent != "sanitized excerpt" || q.Metadata.BuyEnabled == nil || *q.Metadata.BuyEnabled || q.Metadata.RetryAfterSeconds == nil || strings.Contains(w.Body.String(), `"RunID"`) {
		t.Fatal("lost raw fields, diagnostics, metadata or precision")
	}
	if counter.Single.Load() != 1 || counter.Pipelines.Load() != 0 {
		t.Fatal("scalar quote must use HGETALL")
	}
	// A subsequent success preserves past failure diagnostics and resets only
	// consecutive errors; GET must return the stored state without recomputing it.
	recovered := values[0]
	recovered.Run.Status = domain.FetcherSuccess
	recovered.Run.RunID = "recovered"
	recovered.Run.Error = nil
	recovered.Extractors = append([]domain.ExtractorObservation(nil), recovered.Extractors...)
	recovered.Extractors[0].Run.Status = domain.ExtractorSuccess
	recovered.Extractors[0].Run.Error = nil
	if err := store.Save(ctx, recovered); err != nil {
		t.Fatal(err)
	}
	w = get("/admin/fetchers/codes/"+url.PathEscape(codes[0])+"/state", 1)
	var fetcher struct {
		Data view.FetcherState `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &fetcher); err != nil || w.Code != 200 || fetcher.Data.Latest.RunID != "recovered" || fetcher.Data.Latest.Error != nil || fetcher.Data.Statistics.Runs != 2 || fetcher.Data.Statistics.Errors != 1 || fetcher.Data.Statistics.ConsecutiveErrors != 0 || fetcher.Data.Statistics.LastError.HTTPStatusCode == nil {
		t.Fatalf("fetcher state: %s %v", w.Body.String(), err)
	}
	w = get("/admin/extractors/codes/"+url.PathEscape(codes[0])+"/state", 1)
	var extractor struct {
		Data view.ExtractorState `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &extractor); err != nil || w.Code != 200 || extractor.Data.Statistics.Runs != 2 || extractor.Data.LastFieldErrors.Fee.Path != "$.price" {
		t.Fatalf("extractor state: %s %v", w.Body.String(), err)
	}
	for _, n := range []int{1, 10, 100} {
		query := url.Values{}
		for _, code := range codes[:n] {
			query.Add("codes", code)
		}
		for _, path := range []string{"symbols/batch/quotes", "fetchers/batch/states", "extractors/batch/states"} {
			counter.Reset()
			w = get("/admin/"+path+"?"+query.Encode(), 1)
			var many struct {
				Data map[string]json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &many); err != nil || w.Code != 200 || len(many.Data) != n {
				t.Fatalf("set %d: %d %s %v", n, w.Code, w.Body.String(), err)
			}
			if counter.Single.Load() != 0 || counter.Pipelines.Load() != 1 || counter.Transactions.Load() != 0 {
				t.Fatal("set must use one read pipeline")
			}
		}
	}
	for _, path := range []string{"symbols/quotes", "fetchers/states", "extractors/states"} {
		counter.Reset()
		w = get("/admin/"+path, 1)
		var all struct {
			Data map[string]json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &all); err != nil || w.Code != 200 {
			t.Fatalf("all: %d %v", w.Code, err)
		}
		for _, code := range codes {
			if _, ok := all.Data[code]; !ok {
				t.Fatalf("all omitted %s", code)
			}
		}
		if counter.Pipelines.Load() != 1 || counter.Transactions.Load() != 0 {
			t.Fatal("all must pipeline hash reads after SCAN")
		}
	}
	counter.Reset()
	for _, path := range []string{"symbols/batch/quotes", "fetchers/batch/states", "extractors/batch/states"} {
		if w := get("/admin/"+path, 1); w.Code != 400 {
			t.Fatal("empty set accepted")
		}
	}
	if counter.Single.Load() != 0 || counter.Pipelines.Load() != 0 {
		t.Fatal("invalid input reached Redis")
	}
	if w := get("/admin/symbols/codes/"+prefix+"-missing/quotes", 1); w.Code != 404 {
		t.Fatal("missing quote must be 404")
	}
	// Native corrupt data stays an error rather than becoming an empty quote list.
	if err := client.HSet(ctx, "pricing:engine:quotes:"+codes[0], codes[0], "invalid-secret-json").Err(); err != nil {
		t.Fatal(err)
	}
	if w := get(scalar, 1); w.Code != 500 || strings.Contains(w.Body.String(), "secret") {
		t.Fatalf("unsafe corruption error: %d %s", w.Code, w.Body.String())
	}
}
