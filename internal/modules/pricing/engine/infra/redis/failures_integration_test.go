//go:build integration

package redis

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

func TestEngineRedisSerializationCompletesBeforeAnyWrite(t *testing.T) {
	ctx, repo, counter, inputs := setup(t, 2)
	inputs[1].Extractors[0].Quote.Fields.Price.Raw = json.RawMessage(`{`)
	if err := repo.Save(ctx, inputs[1]); err == nil {
		t.Fatal("invalid raw JSON was accepted")
	}
	if err := repo.SaveMany(ctx, inputs); err == nil {
		t.Fatal("batch serialization failure was swallowed")
	}
	if counter.Single.Load() != 0 || counter.Pipelines.Load() != 0 {
		t.Fatal("serialization failure submitted commands")
	}
	if state, err := repo.GetFetcherState(ctx, inputs[0].Run.FetcherCode); err != nil || state != nil {
		t.Fatal("valid sibling was written before batch serialization completed")
	}
}

func TestEngineRedisNativeFailuresAndCancellationRemainVisible(t *testing.T) {
	ctx, repo, counter, inputs := setup(t, 1)
	input, code := inputs[0], inputs[0].Run.FetcherCode
	canceled, stop := context.WithCancel(ctx)
	stop()
	for _, save := range []func() error{
		func() error { return repo.Save(canceled, input) },
		func() error { return repo.SaveMany(canceled, inputs) },
	} {
		if err := save(); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled write: %v", err)
		}
	}
	if counter.Pipelines.Load() != 0 || counter.Single.Load() != 0 {
		t.Fatal("canceled writes reached Redis")
	}
	if _, err := repo.GetFetcherState(canceled, code); !errors.Is(err, context.Canceled) {
		t.Fatal("single read cancellation lost")
	}
	if _, err := repo.GetQuotesBySymbolCodes(canceled, []string{code}); !errors.Is(err, context.Canceled) {
		t.Fatal("batch read cancellation lost")
	}
	if err := repo.Client.Set(ctx, quotesKey(code), "wrong-type", 0).Err(); err != nil {
		t.Fatal(err)
	}
	err := repo.Save(ctx, input)
	if err == nil || !strings.Contains(err.Error(), "WRONGTYPE") {
		t.Fatalf("native transaction command failure was lost: %v", err)
	}
	// Redis transactions do not roll back runtime errors. Report the failure; do
	// not claim the state write was undone or retry and increment its count here.
	state, err := repo.GetFetcherState(ctx, code)
	if err != nil || state == nil || state.Statistics.Runs != 1 {
		t.Fatal("native MULTI/EXEC semantics were misrepresented")
	}
	if _, err := repo.GetQuotesBySymbolCode(ctx, code); err == nil {
		t.Fatal("wrong-type read became an empty result")
	}
	if err := repo.Client.Del(ctx, quotesKey(code)).Err(); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, input); err != nil {
		t.Fatal(err)
	}
	if err := repo.Client.HSet(ctx, quotesKey(code), code, "not-json").Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetQuotesBySymbolCode(ctx, code); err == nil {
		t.Fatal("corrupt quote became an empty result")
	}
	if err := repo.Client.HSet(ctx, extractorKey(code), "runs", "invalid").Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetExtractorState(ctx, code); err == nil {
		t.Fatal("corrupt statistics became zero")
	}
}

func TestEngineRedisDocumentErrorDiagnosticsSurviveRecovery(t *testing.T) {
	ctx, repo, _, inputs := setup(t, 1)
	input := inputs[0]
	failed := &domain.Failure{Kind: domain.FailureInvalidDocument, Message: "invalid document"}
	input.Extractors[0].Run.Status, input.Extractors[0].Quote.Status = domain.ExtractorError, domain.ExtractorError
	input.Extractors[0].Run.Error, input.Extractors[0].Quote.Error = failed, failed
	input.Extractors[0].Quote.Fields = domain.Fields{Price: &domain.FieldResult{Status: domain.FieldError, Error: failed}}
	if err := repo.Save(ctx, input); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, observation(input.Run.ProviderCode, 0)); err != nil {
		t.Fatal(err)
	}
	state, err := repo.GetExtractorState(ctx, input.Run.FetcherCode)
	if err != nil || state.Statistics.Runs != 2 || state.Statistics.Errors != 1 || state.Statistics.ConsecutiveErrors != 0 ||
		state.Latest.Error != nil || state.Statistics.LastError == nil || state.Statistics.LastError.Kind != domain.FailureInvalidDocument ||
		state.LastFieldErrors.Price == nil {
		t.Fatal("document recovery discarded diagnostics")
	}
}
