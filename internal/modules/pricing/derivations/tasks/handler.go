// Package tasks adapts native Asynq tasks to cached asset derivation pipelines.
package tasks

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"

	"github.com/hibiken/asynq"

	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
)

// Result contains execution counts for the jobs monitor. Source values and
// calculation traces stay in the owning Redis caches, outside task metadata.
type Result struct {
	DerivationEventTaskID string `json:"derivation_event_task_id,omitempty"`
	EventTaskID           string `json:"event_task_id,omitempty"`
	Assets                int    `json:"assets"`
	Priced                int    `json:"priced"`
	Unavailable           int    `json:"unavailable"`
	Errors                int    `json:"errors"`
}

func (r *Result) add(value pricedomain.Result) {
	r.Assets++
	switch value.Status {
	case pricedomain.StatusSuccess:
		r.Priced++
	case pricedomain.StatusUnavailable:
		r.Unavailable++
	case pricedomain.StatusError:
		r.Errors++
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
	if errors.Is(err, domain.ErrInvalidInput) || errors.Is(err, domain.ErrNotFound) {
		err = errors.Join(err, asynq.SkipRetry)
	}
	return &runError{cause: err}
}

// Asynq persists Error() as LastErr. Native causes remain available through
// Unwrap without exposing raw SQL, cache contents or provider data to the monitor.
type runError struct{ cause error }

func (e *runError) Error() string {
	switch {
	case errors.Is(e.cause, domain.ErrQueueUnavailable), errors.Is(e.cause, pricedomain.ErrQueueUnavailable):
		return "prices stored; derivation success event could not be queued"
	case errors.Is(e.cause, domain.ErrInvalidInput):
		return "invalid derivation task input"
	case errors.Is(e.cause, domain.ErrNotFound):
		return "asset pricing configuration is missing or inactive"
	default:
		return "derivation execution failed"
	}
}
func (e *runError) Unwrap() error { return e.cause }

// Retain stored-price counts and accepted event IDs even when publication fails.
func completePublication(task *asynq.Task, result Result, publicationErr error) error {
	writeErr := complete(task, result)
	if publicationErr != nil {
		return failure(errors.Join(publicationErr, writeErr))
	}
	return writeErr
}
