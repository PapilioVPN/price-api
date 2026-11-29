// Package execution prepares and executes declarative login steps without storage ownership.
package execution

import (
	"context"
	"errors"
	"sync"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
)

// Gateway returns a fully read, closed response; it retains no borrowed HTTP body.
type Gateway interface {
	Do(context.Context, httpconfig.Request) (domain.Response, error)
}

type bindings struct {
	Inputs map[string]string
	Values map[string]any
}

// Executor reuses immutable prepared requests/paths by provider and configuration revision.
// Keep one executor alongside the caller-owned HTTP client. Each execution has its own captures.
type Executor struct {
	Gateway Gateway
	plans   sync.Map
}

// Forget discards preparation for a removed configuration; no credentials are changed.
func (e *Executor) Forget(providerID int64) { e.plans.Delete(providerID) }

// Execute returns credentials only when all selected steps, captures and outputs succeed.
func (e *Executor) Execute(ctx context.Context, input domain.Login) (map[string]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !input.IsActive {
		return nil, domain.ErrInactive
	}
	if e.Gateway == nil {
		return nil, errors.New("login HTTP gateway is required")
	}
	prepared, err := e.prepared(input)
	if err != nil {
		return nil, err
	}
	data := bindings{Inputs: input.Inputs, Values: make(map[string]any)}
	responses := make(map[string]*response, len(prepared.steps))
	for _, step := range prepared.steps {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if step.when != nil {
			prior := responses[step.whenStep]
			if prior == nil {
				return nil, stepError(step.code, "condition references an unexecuted step", nil)
			}
			matched, err := step.when.matches(prior)
			if err != nil {
				return nil, stepError(step.code, "evaluate condition", err)
			}
			if !matched {
				continue
			}
		}
		request, err := httpconfig.Render(step.request, data)
		if err != nil {
			return nil, stepError(step.code, "render request", err)
		}
		result, err := e.Gateway.Do(ctx, request)
		if err != nil {
			return nil, stepError(step.code, "HTTP request", err)
		}
		response := &response{Response: result}
		accepted, err := step.success.matches(response)
		if err != nil {
			return nil, stepError(step.code, "check response", err)
		}
		if !accepted {
			return nil, stepError(step.code, "response did not match success condition", nil)
		}
		for _, capture := range step.captures {
			value, found, err := capture.selector.read(response)
			if err != nil {
				return nil, stepError(step.code, "extract response value", err)
			}
			if !found || value == nil {
				if capture.required {
					return nil, stepError(step.code, "required response value is missing or null", nil)
				}
				continue
			}
			data.Values[capture.name] = value
		}
		responses[step.code] = response
	}
	result := make(map[string]string, len(prepared.outputs))
	for name, output := range prepared.outputs {
		value, err := httpconfig.RenderText(output, data)
		if err != nil {
			return nil, stepError("outputs", "render credentials", err)
		}
		result[name] = value
	}
	return result, nil
}

func (e *Executor) prepared(input domain.Login) (*plan, error) {
	if !input.UpdatedAt.IsZero() {
		if cached, found := e.plans.Load(input.ProviderID); found {
			prepared := cached.(*plan)
			if prepared.version.Equal(input.UpdatedAt) {
				return prepared, nil
			}
		}
	}
	prepared, err := prepare(input)
	if err == nil && !input.UpdatedAt.IsZero() {
		e.plans.Store(input.ProviderID, prepared)
	}
	return prepared, err
}

func stepError(code, operation string, cause error) error {
	return &domain.StepError{Step: code, Operation: operation, Cause: cause}
}
