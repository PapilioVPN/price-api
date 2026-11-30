package tasks

import (
	"context"
	"encoding/json"
	"time"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/services"
)

type CompactHandler struct{ Command services.Compact }

func (h CompactHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	result, err := h.Command.Run(ctx, time.Now().UTC())
	if err != nil {
		return &compactionError{cause: err}
	}
	data, err := json.Marshal(result)
	if err != nil {
		return &compactionError{cause: err}
	}
	_, err = task.ResultWriter().Write(data)
	if err != nil {
		return &compactionError{cause: err}
	}
	return nil
}

type compactionError struct{ cause error }

func (e *compactionError) Error() string { return "chart history compaction failed" }
func (e *compactionError) Unwrap() error { return e.cause }
