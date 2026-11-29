// Package pipelines coordinates configuration reads, HTTP, extraction and storage
// without retaining borrowed connections between phases.
package pipelines

import (
	"context"
	"errors"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/execution"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/extraction"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	logindomain "github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
)

// Result distinguishes observed source failures from pipeline/storage failures.
// Err retains native source causes separately from coordination/storage errors.
// Response is internal materialized data for response-based recovery decisions;
// never serialize this result into task output, public responses or logs.
type Result struct {
	FetcherID   int64
	ProviderID  int64
	Observation domain.FetcherObservation
	Response    domain.Response
	Err         error
	Recovery    logindomain.RecoveryObservation
}

// interpret is an in-memory phase over one fetcher's already closed response.
// A mapping failure stays in the observation; only interrupted processing aborts.
func interpret(ctx context.Context, processor *extraction.Processor, input domain.FetcherConfiguration, fetched execution.Result) (Result, error) {
	results, err := processor.Extract(ctx, input, fetched.Run, fetched.Response)
	if err != nil {
		return Result{}, err
	}
	result := Result{FetcherID: input.ID, ProviderID: input.ProviderID, Response: fetched.Response, Err: fetched.Err,
		Recovery: logindomain.RecoveryObservation{ProviderID: input.ProviderID, Rule: input.AutoLogin, UpdatedAt: input.LoginUpdatedAt,
			MissingCredentials: len(input.Credentials) == 0, Response: logindomain.Response{StatusCode: fetched.Response.StatusCode, Headers: fetched.Response.Headers, Body: fetched.Response.Body}},
		Observation: domain.FetcherObservation{Run: fetched.Run, Extractors: make([]domain.ExtractorObservation, len(results))}}
	for i, extracted := range results {
		result.Observation.Extractors[i] = domain.ExtractorObservation{Run: extracted.Run, Quote: extracted.Quote}
		result.Err = errors.Join(result.Err, extracted.Err)
	}
	return result, nil
}
