// Package tasks adapts incoming login tasks to the application pipeline.
package tasks

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
	loginqueue "github.com/PapilioVPN/price-api/internal/modules/sources/logins/infra/asynq"
)

type Handler struct {
	Pipeline pipelines.Single
	Events   loginqueue.Client
}

// Result contains nonsecret completion metadata. Credentials remain in provider storage.
type Result struct {
	ProviderID        int64  `json:"provider_id"`
	CredentialsStored bool   `json:"credentials_stored"`
	FollowupTaskID    string `json:"followup_task_id"`
}

func (h Handler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var payload loginqueue.Payload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil || payload.ProviderID <= 0 {
		return errors.Join(errors.New("invalid login task payload"), asynq.SkipRetry)
	}
	if _, err := h.Pipeline.Run(ctx, payload.ProviderID); err != nil {
		return failure(err)
	}
	return complete(ctx, task, payload.ProviderID, h.Events)
}

// The success event is published only after credential storage returns. If
// publication fails, committed credentials remain; native configured retries are
// at least once and can repeat external login. No distributed atomicity is claimed.
func complete(ctx context.Context, task *asynq.Task, providerID int64, events loginqueue.Client) error {
	event, err := events.PublishSucceeded(ctx, providerID)
	if err != nil {
		return &runError{cause: err}
	}
	data, err := json.Marshal(Result{ProviderID: providerID, CredentialsStored: true, FollowupTaskID: event.ID})
	if err != nil {
		return &runError{cause: err}
	}
	if _, err := task.ResultWriter().Write(data); err != nil {
		return &runError{cause: err}
	}
	return nil
}

func failure(err error) error {
	if errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrProviderNotFound) ||
		errors.Is(err, domain.ErrInactive) || errors.Is(err, domain.ErrInvalidInput) || errors.Is(err, domain.ErrAutoLoginDisabled) {
		err = errors.Join(err, asynq.SkipRetry)
	}
	return &runError{cause: err}
}

// Native SQL errors may contain secrets. Asynq persists Error() as LastErr.
type runError struct{ cause error }

func (e *runError) Error() string {
	if errors.Is(e.cause, domain.ErrQueueUnavailable) {
		return "credentials stored; login success event could not be queued"
	}
	var step *domain.StepError
	if errors.As(e.cause, &step) {
		return step.Error()
	}
	if errors.Is(e.cause, domain.ErrInactive) {
		return "login configuration is inactive"
	}
	if errors.Is(e.cause, domain.ErrAutoLoginDisabled) {
		return "automatic login is disabled"
	}
	if errors.Is(e.cause, domain.ErrNotFound) {
		return "login configuration not found"
	}
	return "login execution failed"
}
func (e *runError) Unwrap() error { return e.cause }
