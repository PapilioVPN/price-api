// Package tasks adapts native engine tasks to the owning execution pipelines.
package tasks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	loginrecovery "github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/recovery"
	logindomain "github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
)

// Result is nonsecret execution metadata for the native jobs monitor. Field data,
// raw responses, credentials and native error causes stay out of task results.
type Result struct {
	Fetchers          int `json:"fetchers"`
	FetcherErrors     int `json:"fetcher_errors"`
	Extractors        int `json:"extractors"`
	ExtractorErrors   int `json:"extractor_errors"`
	SkippedExtractors int `json:"skipped_extractors"`
	LoginRequests     int `json:"auto_login_requests"`
}

// All collection scopes publish recovery only after their native set write has
// completed. The login owner evaluates rules and deduplicates providers in memory.
func afterCollection(ctx context.Context, recovery loginrecovery.Collection, results []pipelines.Result) (Result, error) {
	var summary Result
	inputs := make([]logindomain.RecoveryObservation, len(results))
	for i, result := range results {
		summary.add(result)
		inputs[i] = result.Recovery
	}
	count, err := recovery.Request(ctx, inputs)
	summary.LoginRequests = count
	return summary, err
}

func (r *Result) add(result pipelines.Result) {
	r.Fetchers++
	if result.Observation.Run.Status == domain.FetcherError {
		r.FetcherErrors++
	}
	for _, item := range result.Observation.Extractors {
		r.Extractors++
		switch item.Run.Status {
		case domain.ExtractorError, domain.ExtractorPartial:
			r.ExtractorErrors++
		case domain.ExtractorFetchFailed:
			r.SkippedExtractors++
		}
	}
}

func complete(task *asynq.Task, result Result) error {
	data, err := json.Marshal(result)
	if err != nil {
		return failure(err)
	}
	_, err = task.ResultWriter().Write(data)
	if err != nil {
		return failure(err)
	}
	return nil
}

func decode[T any](data []byte, target *T) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return domain.ErrInvalidInput
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return errors.Join(domain.ErrInvalidInput, err)
	}
	if err := decoder.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return errors.Join(domain.ErrInvalidInput, err)
	}
	return nil
}

func failure(err error) error {
	if errors.Is(err, domain.ErrInvalidInput) || errors.Is(err, domain.ErrNotFound) || errors.Is(err, settingsdomain.ErrNotFound) {
		err = errors.Join(err, asynq.SkipRetry)
	}
	return &runError{cause: err}
}

// Asynq persists Error() as LastErr. Keep native SQL/Redis details inspectable
// through Unwrap without printing configuration or provider response data.
type runError struct{ cause error }

func (e *runError) Error() string {
	if errors.Is(e.cause, logindomain.ErrQueueUnavailable) {
		return "engine results stored; automatic login could not be queued"
	}
	if errors.Is(e.cause, domain.ErrNotFound) {
		return "fetcher configuration is missing or inactive"
	}
	if errors.Is(e.cause, settingsdomain.ErrNotFound) {
		return "pricing settings are not configured"
	}
	if errors.Is(e.cause, domain.ErrInvalidInput) {
		return "invalid engine task input"
	}
	return "engine execution failed"
}
func (e *runError) Unwrap() error { return e.cause }
