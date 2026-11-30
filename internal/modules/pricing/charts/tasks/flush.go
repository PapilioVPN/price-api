// Package tasks adapts native Asynq work to chart persistence.
package tasks

import (
	"context"
	"encoding/json"
	"time"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/services"
)

type FlushHandler struct{ Command *services.Flush }

func (h FlushHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	result, err := h.Command.Run(ctx, time.Now().UTC())
	if err != nil {
		return &flushError{cause: err}
	}
	data, err := json.Marshal(result)
	if err != nil {
		return &flushError{cause: err}
	}
	_, err = task.ResultWriter().Write(data)
	if err != nil {
		return &flushError{cause: err}
	}
	return nil
}

type flushError struct{ cause error }

func (e *flushError) Error() string {
	return "chart candle persistence failed"
}
func (e *flushError) Unwrap() error { return e.cause }
