// Package tasks adapts native Asynq tasks to bubbles pipelines.
package tasks

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	"github.com/hibiken/asynq"
)

func validCode(code string) bool {
	return strings.TrimSpace(code) != "" && utf8.RuneCountInString(code) <= 55
}

// Result contains execution counts for the jobs monitor. Source values and
// calculation traces stay in the owning Redis caches, outside task metadata.
type Result struct {
	Bubbles     int `json:"bubbles"`
	Priced      int `json:"priced"`
	Unavailable int `json:"unavailable"`
	Errors      int `json:"errors"`
}

func (r *Result) add(value domain.Result) {
	r.Bubbles++
	switch value.Status {
	case domain.StatusSuccess:
		r.Priced++
	case domain.StatusUnavailable:
		r.Unavailable++
	case domain.StatusError:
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
		return domain.ErrInvalidRun
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return errors.Join(domain.ErrInvalidRun, err)
	}
	if err := decoder.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return errors.Join(domain.ErrInvalidRun, err)
	}
	return nil
}

func failure(err error) error {
	if errors.Is(err, domain.ErrInvalidRun) || errors.Is(err, domain.ErrNotFound) {
		err = errors.Join(err, asynq.SkipRetry)
	}
	return &runError{cause: err}
}

// Asynq persists Error() as LastErr. Native causes remain available through
// Unwrap without exposing raw SQL, cache contents or provider data to the monitor.
type runError struct{ cause error }

func (e *runError) Error() string {
	switch {
	case errors.Is(e.cause, domain.ErrInvalidRun):
		return "invalid bubbles task input"
	case errors.Is(e.cause, domain.ErrNotFound):
		return "bubble pricing configuration is missing or inactive"
	default:
		return "bubbles execution failed"
	}
}
func (e *runError) Unwrap() error { return e.cause }
