package configurations

import (
	"encoding/json"
	"net/http"
	"net/url"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
)

// SaveRequest replaces the complete definition. Activity must be explicit, including false.
type SaveRequest struct {
	IsActive  *bool             `json:"is_active"`
	Inputs    map[string]string `json:"inputs"`
	Steps     []Step            `json:"steps"`
	Outputs   map[string]string `json:"outputs"`
	AutoLogin AutoLogin         `json:"auto_login"`
}

type Step struct {
	Code    string            `json:"code"`
	Request Request           `json:"request"`
	When    *StepCondition    `json:"when"`
	Success ResponseCondition `json:"success"`
	Capture []Capture         `json:"capture"`
}

// Request preserves repeated header/query values and uses a Go duration string for timeout.
type Request struct {
	Method  string      `json:"method"`
	URL     string      `json:"url"`
	Headers http.Header `json:"headers"`
	Query   url.Values  `json:"query"`
	Body    *string     `json:"body"`
	Timeout string      `json:"timeout"`
}

type StepCondition struct {
	Step  string            `json:"step"`
	Match ResponseCondition `json:"match"`
}

type ResponseCondition struct {
	StatusCodes []int   `json:"status_codes"`
	Checks      []Check `json:"checks"`
}

type Selector struct {
	Source domain.ValueSource `json:"source"`
	Path   string             `json:"path"`
}

type Check struct {
	Selector Selector          `json:"selector"`
	Operator domain.Comparison `json:"operator"`
	Value    json.RawMessage   `json:"value,omitempty"`
}

type Capture struct {
	Name     string   `json:"name"`
	Selector Selector `json:"selector"`
	Required bool     `json:"required"`
}

type AutoLogin struct {
	Enabled              bool                `json:"enabled"`
	OnMissingCredentials bool                `json:"on_missing_credentials"`
	Triggers             []ResponseCondition `json:"triggers"`
}

// LoginResponse describes configuration, never a provider profile or a login execution.
type LoginResponse struct {
	ProviderID int64             `json:"provider_id"`
	IsActive   bool              `json:"is_active"`
	Inputs     map[string]string `json:"inputs"`
	Steps      []Step            `json:"steps"`
	Outputs    map[string]string `json:"outputs"`
	AutoLogin  AutoLogin         `json:"auto_login"`
	CreatedAt  time.Time         `json:"created_at"`
	UpdatedAt  time.Time         `json:"updated_at"`
}

func conditionResponse(input domain.ResponseCondition) ResponseCondition {
	result := ResponseCondition{StatusCodes: input.StatusCodes, Checks: make([]Check, len(input.Checks))}
	for i, check := range input.Checks {
		result.Checks[i] = Check{Selector: Selector{Source: check.Selector.Source, Path: check.Selector.Path}, Operator: check.Operator, Value: check.Value}
	}
	return result
}

func loginResponse(input domain.Login) LoginResponse {
	result := LoginResponse{ProviderID: input.ProviderID, IsActive: input.IsActive, Inputs: input.Inputs, Outputs: input.Outputs,
		CreatedAt: input.CreatedAt, UpdatedAt: input.UpdatedAt, Steps: make([]Step, len(input.Steps)),
		AutoLogin: AutoLogin{Enabled: input.AutoLogin.Enabled, OnMissingCredentials: input.AutoLogin.OnMissingCredentials,
			Triggers: make([]ResponseCondition, len(input.AutoLogin.Triggers))}}
	for i, step := range input.Steps {
		item := Step{Code: step.Code, Request: Request{Method: step.Request.Method, URL: step.Request.URL,
			Headers: step.Request.Headers, Query: step.Request.Query, Body: step.Request.Body, Timeout: step.Request.Timeout.String()},
			Success: conditionResponse(step.Success), Capture: make([]Capture, len(step.Capture))}
		if step.When != nil {
			item.When = &StepCondition{Step: step.When.Step, Match: conditionResponse(step.When.Match)}
		}
		for j, capture := range step.Capture {
			item.Capture[j] = Capture{Name: capture.Name, Required: capture.Required,
				Selector: Selector{Source: capture.Selector.Source, Path: capture.Selector.Path}}
		}
		result.Steps[i] = item
	}
	for i, condition := range input.AutoLogin.Triggers {
		result.AutoLogin.Triggers[i] = conditionResponse(condition)
	}
	return result
}
