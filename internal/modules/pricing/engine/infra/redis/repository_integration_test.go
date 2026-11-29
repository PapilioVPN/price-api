//go:build integration

package redis

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/extraction"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	extractordomain "github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

func observation(prefix string, n int) domain.FetcherObservation {
	code := fmt.Sprintf("%s-%d", prefix, n)
	at := time.Date(2026, 1, 1, 0, 0, n, 123, time.UTC)
	value, buy, sell, fee := int64(math.MaxInt64), int64(0), int64(123), int64(-1)
	statusCode, disabled := 200, false
	quote := domain.Quote{RunID: code, ProviderCode: prefix, GroupCode: "domestic", FetcherCode: code, ExtractorCode: code,
		SymbolCode: code, Currency: "rial", ObservedAt: at, Status: domain.ExtractorSuccess,
		Fields: domain.Fields{
			Price:     &domain.FieldResult{Value: &value, Raw: json.RawMessage(`9223372036854775807.99`), Status: domain.FieldAvailable},
			BuyPrice:  &domain.FieldResult{Value: &buy, Raw: json.RawMessage(`0`), Status: domain.FieldAvailable},
			SellPrice: &domain.FieldResult{Value: &sell, Raw: json.RawMessage(`"123"`), Status: domain.FieldAvailable},
			Fee:       &domain.FieldResult{Value: &fee, Raw: json.RawMessage(`-1.9`), Status: domain.FieldAvailable}},
		Metadata: domain.Metadata{BuyEnabled: &disabled}}
	return domain.FetcherObservation{
		Run: domain.FetcherRun{RunID: code, ProviderCode: prefix, FetcherCode: code, StartedAt: at.Add(-time.Second),
			FinishedAt: at, Status: domain.FetcherSuccess, HTTPStatusCode: &statusCode},
		Extractors: []domain.ExtractorObservation{{Quote: quote,
			Run: domain.ExtractorRun{RunID: code, FetcherCode: code, ExtractorCode: code, SymbolCode: code,
				StartedAt: at, FinishedAt: at.Add(time.Millisecond), Status: domain.ExtractorSuccess}}}}
}

func setup(t *testing.T, count int) (context.Context, Repository, *testutil.RedisCounter, []domain.FetcherObservation) {
	t.Helper()
	ctx, client, counter := testutil.Redis(t)
	prefix := "test-" + uuid.NewString()
	inputs, keys := make([]domain.FetcherObservation, count), make([]string, 0, 3*count)
	for i := range inputs {
		inputs[i] = observation(prefix, i)
		code := inputs[i].Run.FetcherCode
		keys = append(keys, fetcherKey(code), extractorKey(code), quotesKey(code))
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		if len(keys) > 0 {
			if err := client.Del(cleanup, keys...).Err(); err != nil {
				t.Errorf("clean engine test keys: %v", err)
			}
		}
	})
	return ctx, Repository{Client: client}, counter, inputs
}

func assertPipeline(t *testing.T, counter *testutil.RedisCounter, transactions int64) {
	t.Helper()
	if counter.Single.Load() != 0 || counter.Pipelines.Load() != 1 || counter.Transactions.Load() != transactions {
		t.Fatalf("storage dispatches: singles=%d pipelines=%d transactions=%d", counter.Single.Load(), counter.Pipelines.Load(), counter.Transactions.Load())
	}
}

func TestEngineRedisLatestQuotesAreExactAndDoNotExpire(t *testing.T) {
	ctx, repo, counter, inputs := setup(t, 2)
	input := inputs[0]
	// Several fetchers from one provider retain independent symbol observations.
	second := inputs[1]
	second.Extractors[0].Quote.SymbolCode = input.Extractors[0].Quote.SymbolCode
	second.Extractors[0].Run.SymbolCode = input.Extractors[0].Run.SymbolCode
	if err := repo.Save(ctx, input); err != nil {
		t.Fatal(err)
	}
	assertPipeline(t, counter, 1)
	counter.Reset()
	if err := repo.Save(ctx, second); err != nil {
		t.Fatal(err)
	}
	assertPipeline(t, counter, 1)
	quotes, err := repo.GetQuotesBySymbolCode(ctx, input.Run.FetcherCode)
	if err != nil || len(quotes) != 2 {
		t.Fatalf("symbol quotes: count=%d error=%v", len(quotes), err)
	}
	for i, quote := range quotes {
		want := []domain.Quote{input.Extractors[0].Quote, second.Extractors[0].Quote}[i]
		if !reflect.DeepEqual(quote, want) {
			t.Fatal("integer precision, raw value, metadata or independent quote identity lost")
		}
	}
	for _, key := range []string{quotesKey(input.Run.FetcherCode), fetcherKey(input.Run.FetcherCode), extractorKey(input.Run.FetcherCode)} {
		if ttl, err := repo.Client.TTL(ctx, key).Result(); err != nil || ttl != -1 {
			t.Fatalf("unexpected expiry: ttl=%v error=%v", ttl, err)
		}
	}
	// Submission order, rather than a timestamp comparison, chooses latest state.
	updated := input
	updated.Extractors = append([]domain.ExtractorObservation(nil), input.Extractors...)
	updated.Extractors[0].Quote.RunID = "replacement"
	updated.Extractors[0].Quote.ObservedAt = time.Unix(1, 0)
	updated.Extractors[0].Quote.Fields = domain.Fields{}
	if err := repo.Save(ctx, updated); err != nil {
		t.Fatal(err)
	}
	quotes, err = repo.GetQuotesBySymbolCode(ctx, input.Run.FetcherCode)
	if err != nil || len(quotes) != 2 || quotes[0].RunID != "replacement" || quotes[0].Fields.Price != nil {
		t.Fatal("latest quote merged stale values or discarded sibling sources")
	}
}

func TestEngineRedisCountersPreserveErrorsAfterRecovery(t *testing.T) {
	ctx, repo, _, inputs := setup(t, 1)
	input := inputs[0]
	code := input.Run.FetcherCode
	if err := repo.Save(ctx, input); err != nil {
		t.Fatal(err)
	}
	initial, err := repo.GetExtractorState(ctx, code)
	if err != nil || initial.Statistics.Runs != 1 || initial.Statistics.Errors != 0 || initial.Statistics.LastSuccessAt == nil {
		t.Fatal("initial extractor success lost")
	}
	buyError := &domain.Failure{Kind: domain.FailureInvalidValue, Path: "$.buy", Message: "invalid buy"}
	sellError := &domain.Failure{Kind: domain.FailureMissingPath, Path: "$.sell", Message: "missing sell"}
	extraction := &input.Extractors[0]
	extraction.Run.Status, extraction.Quote.Status = domain.ExtractorPartial, domain.ExtractorPartial
	extraction.Quote.Fields.BuyPrice = &domain.FieldResult{Raw: json.RawMessage(`"invalid"`), Status: domain.FieldError, Error: buyError}
	extraction.Quote.Fields.SellPrice = &domain.FieldResult{Status: domain.FieldError, Error: sellError}
	for range 2 {
		if err := repo.Save(ctx, input); err != nil {
			t.Fatal(err)
		}
	}
	state, err := repo.GetExtractorState(ctx, code)
	if err != nil || state.Statistics.Runs != 3 || state.Statistics.Errors != 2 || state.Statistics.ConsecutiveErrors != 2 ||
		state.LastFieldErrors.BuyPrice.Path != "$.buy" || state.LastFieldErrors.SellPrice.Path != "$.sell" {
		t.Fatal("partial failures were counted per field or diagnostics were lost")
	}
	// Parent failure replaces current prices but does not increment extractor stats.
	statusCode := 401
	input.Run.Status = domain.FetcherError
	input.Run.Error = &domain.Failure{Kind: domain.FailureHTTP, HTTPStatusCode: &statusCode, Message: "HTTP failure"}
	extraction.Run.Status, extraction.Quote.Status = domain.ExtractorFetchFailed, domain.ExtractorFetchFailed
	extraction.Run.Error, extraction.Quote.Error = input.Run.Error, input.Run.Error
	extraction.Quote.Fields = domain.Fields{Price: &domain.FieldResult{Status: domain.FieldError, Error: input.Run.Error}}
	if err := repo.Save(ctx, input); err != nil {
		t.Fatal(err)
	}
	state, err = repo.GetExtractorState(ctx, code)
	if err != nil || state.Statistics.Runs != 3 || state.Statistics.Errors != 2 || state.Statistics.ConsecutiveErrors != 2 || state.Latest.Status != domain.ExtractorFetchFailed {
		t.Fatal("parent failure was counted as an extractor attempt")
	}
	quotes, err := repo.GetQuotesBySymbolCode(ctx, code)
	if err != nil || quotes[0].Fields.Price.Value != nil || quotes[0].Fields.BuyPrice != nil || quotes[0].Status != domain.ExtractorFetchFailed {
		t.Fatal("fetch failure retained stale prices")
	}
	// Market closure is an executed, non-error outcome; it is not an available price.
	input.Run.Status, input.Run.Error = domain.FetcherSuccess, nil
	extraction.Run.Status, extraction.Quote.Status = domain.ExtractorMarketClosed, domain.ExtractorMarketClosed
	extraction.Run.Error, extraction.Quote.Error = nil, nil
	extraction.Quote.Fields = domain.Fields{Price: &domain.FieldResult{Status: domain.FieldMarketClosed}}
	if err := repo.Save(ctx, input); err != nil {
		t.Fatal(err)
	}
	state, err = repo.GetExtractorState(ctx, code)
	if err != nil || state.Statistics.Runs != 4 || state.Statistics.Errors != 2 || state.Statistics.ConsecutiveErrors != 0 ||
		!state.Statistics.LastSuccessAt.Equal(*initial.Statistics.LastSuccessAt) {
		t.Fatal("closure invented an available success or counted an error")
	}
	input = observation(input.Run.ProviderCode, 0)
	if err := repo.Save(ctx, input); err != nil {
		t.Fatal(err)
	}
	state, err = repo.GetExtractorState(ctx, code)
	if err != nil || state.Statistics.Runs != 5 || state.Statistics.Errors != 2 || state.Latest.Error != nil || state.Statistics.LastErrorAt == nil ||
		!reflect.DeepEqual(state.LastFieldErrors.BuyPrice, buyError) || !reflect.DeepEqual(state.LastFieldErrors.SellPrice, sellError) {
		t.Fatal("recovery discarded previous field diagnostics")
	}
	fetcher, err := repo.GetFetcherState(ctx, code)
	if err != nil || fetcher.Statistics.Runs != 6 || fetcher.Statistics.Errors != 1 || fetcher.Statistics.ConsecutiveErrors != 0 ||
		fetcher.Latest.Error != nil || fetcher.Statistics.LastError == nil || *fetcher.Statistics.LastError.HTTPStatusCode != 401 {
		t.Fatal("fetcher recovery lost its counters or previous error")
	}
}

func TestEngineRedisPreservesActualExtractionOutcomes(t *testing.T) {
	ctx, repo, _, inputs := setup(t, 1)
	input := inputs[0]
	code := input.Run.FetcherCode
	configuration := domain.FetcherConfiguration{Code: code, ProviderCode: input.Run.ProviderCode, GroupCode: "domestic",
		Extractors: []domain.ExtractorConfiguration{{Code: code, SymbolCode: code, Currency: "rial", Format: extractordomain.FormatJSON,
			Fields: extractordomain.Fields{
				Price:     &extractordomain.Field{Path: "$.price", OnMissing: extractordomain.MissingError},
				BuyPrice:  &extractordomain.Field{Path: "$.buy", OnMissing: extractordomain.MissingError},
				SellPrice: &extractordomain.Field{Path: "$.sell", OnMissing: extractordomain.MissingMarketClosed},
				Fee:       &extractordomain.Field{Path: "$.fee", OnMissing: extractordomain.MissingOmit}}}}}
	var processor extraction.Processor
	results, err := processor.Extract(ctx, configuration, input.Run, domain.Response{Body: []byte(`{"price":123456.99,"buy":"invalid","fee":null}`)})
	if err != nil || len(results) != 1 || results[0].Err == nil {
		t.Fatalf("extract: count=%d error=%v", len(results), err)
	}
	input.Extractors = []domain.ExtractorObservation{{Run: results[0].Run, Quote: results[0].Quote}}
	if err := repo.Save(ctx, input); err != nil {
		t.Fatal(err)
	}
	quotes, err := repo.GetQuotesBySymbolCode(ctx, code)
	if err != nil || len(quotes) != 1 || !reflect.DeepEqual(quotes[0], results[0].Quote) {
		t.Fatal("persisting actual extraction changed values, raw data or independent statuses")
	}
	state, err := repo.GetExtractorState(ctx, code)
	if err != nil || state.Statistics.Runs != 1 || state.Statistics.Errors != 1 || state.LastFieldErrors.BuyPrice == nil ||
		state.LastFieldErrors.BuyPrice.Kind != domain.FailureInvalidValue {
		t.Fatal("actual field failure was not retained in execution statistics")
	}
}
