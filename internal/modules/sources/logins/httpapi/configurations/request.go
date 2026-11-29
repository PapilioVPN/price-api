package configurations

import (
	"errors"
	"fmt"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
)

// Only wire conversion belongs here; declaration policy remains in the owning service.
func (r SaveRequest) configuration() (domain.Configuration, error) {
	if r.IsActive == nil {
		return domain.Configuration{}, &domain.ValidationError{Field: "is_active", Cause: errors.New("explicit activity is required")}
	}
	result := domain.Configuration{IsActive: *r.IsActive, Inputs: r.Inputs, Outputs: r.Outputs,
		Steps: make([]domain.Step, len(r.Steps)), AutoLogin: r.AutoLogin.domain()}
	for i, step := range r.Steps {
		timeout, err := time.ParseDuration(step.Request.Timeout)
		if err != nil {
			return domain.Configuration{}, &domain.ValidationError{Field: fmt.Sprintf("steps[%d].request.timeout", i), Cause: err}
		}
		item := domain.Step{Code: step.Code,
			Request: httpconfig.Request{Method: step.Request.Method, URL: step.Request.URL, Headers: step.Request.Headers,
				Query: step.Request.Query, Body: step.Request.Body, Timeout: timeout},
			Success: step.Success.domain(), Capture: make([]domain.Capture, len(step.Capture))}
		if step.When != nil {
			item.When = &domain.StepCondition{Step: step.When.Step, Match: step.When.Match.domain()}
		}
		for j, capture := range step.Capture {
			item.Capture[j] = domain.Capture{Name: capture.Name, Required: capture.Required,
				Selector: domain.Selector{Source: capture.Selector.Source, Path: capture.Selector.Path}}
		}
		result.Steps[i] = item
	}
	return result, nil
}

func (c ResponseCondition) domain() domain.ResponseCondition {
	result := domain.ResponseCondition{StatusCodes: c.StatusCodes, Checks: make([]domain.Check, len(c.Checks))}
	for i, check := range c.Checks {
		result.Checks[i] = domain.Check{Selector: domain.Selector{Source: check.Selector.Source, Path: check.Selector.Path}, Operator: check.Operator, Value: check.Value}
	}
	return result
}

func (a AutoLogin) domain() domain.AutoLogin {
	result := domain.AutoLogin{Enabled: a.Enabled, OnMissingCredentials: a.OnMissingCredentials, Triggers: make([]domain.ResponseCondition, len(a.Triggers))}
	for i, condition := range a.Triggers {
		result.Triggers[i] = condition.domain()
	}
	return result
}
