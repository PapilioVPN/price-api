package services_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
)

func configuration() domain.Configuration {
	body := `{"username":{{json .Inputs.username}}}`
	return domain.Configuration{IsActive: true, Inputs: map[string]string{"username": "کاربر", "password": "private-test-value"},
		Steps: []domain.Step{{Code: "login", Request: httpconfig.Request{Method: "POST", URL: "https://example.invalid/login", Body: &body,
			Timeout: time.Second, Headers: http.Header{"Content-Type": {"application/json"}}},
			Success: domain.ResponseCondition{StatusCodes: []int{200}},
			Capture: []domain.Capture{{Name: "token", Required: true, Selector: domain.Selector{Source: domain.ValueJSONPath, Path: "$.token"}}}}},
		Outputs:   map[string]string{"Authorization": "Bearer {{.Values.token}}"},
		AutoLogin: domain.AutoLogin{Enabled: true, OnMissingCredentials: true},
	}
}

func TestInvalidLoginConfigurationStopsBeforeStorage(t *testing.T) {
	// No repository is supplied: reaching storage would fail the test immediately.
	service := services.Single{}
	for _, test := range []struct {
		name   string
		change func(*domain.Configuration)
	}{
		{"empty steps", func(c *domain.Configuration) { c.Steps = nil }},
		{"empty outputs", func(c *domain.Configuration) { c.Outputs = nil }},
		{"step code", func(c *domain.Configuration) { c.Steps[0].Code = " " }},
		{"duplicate step", func(c *domain.Configuration) { c.Steps = append(c.Steps, c.Steps[0]) }},
		{"future response", func(c *domain.Configuration) { c.Steps[0].When = &domain.StepCondition{Step: "future"} }},
		{"method", func(c *domain.Configuration) { c.Steps[0].Request.Method = "BAD METHOD" }},
		{"timeout", func(c *domain.Configuration) { c.Steps[0].Request.Timeout = 0 }},
		{"URL", func(c *domain.Configuration) { c.Steps[0].Request.URL = "file:///tmp/login" }},
		{"template", func(c *domain.Configuration) { c.Steps[0].Request.URL = "{{unsupported .Inputs.username}}" }},
		{"header name", func(c *domain.Configuration) { c.Steps[0].Request.Headers = http.Header{"bad header": {"value"}} }},
		{"header value", func(c *domain.Configuration) {
			c.Steps[0].Request.Headers = http.Header{"X-Key": {"value\r\nBad: injected"}}
		}},
		{"success", func(c *domain.Configuration) { c.Steps[0].Success = domain.ResponseCondition{} }},
		{"status", func(c *domain.Configuration) { c.Steps[0].Success.StatusCodes = []int{999} }},
		{"capture name", func(c *domain.Configuration) { c.Steps[0].Capture[0].Name = " " }},
		{"selector source", func(c *domain.Configuration) { c.Steps[0].Capture[0].Selector.Source = "unknown" }},
		{"selector path", func(c *domain.Configuration) { c.Steps[0].Capture[0].Selector.Path = " " }},
		{"output name", func(c *domain.Configuration) { c.Outputs[" "] = "value" }},
		{"output template", func(c *domain.Configuration) { c.Outputs["Authorization"] = "{{unsupported}}" }},
		{"automatic trigger", func(c *domain.Configuration) { c.AutoLogin.OnMissingCredentials = false }},
		{"empty trigger", func(c *domain.Configuration) { c.AutoLogin.Triggers = []domain.ResponseCondition{{}} }},
		{"check operator", func(c *domain.Configuration) {
			c.Steps[0].Success.Checks = []domain.Check{{Selector: c.Steps[0].Capture[0].Selector, Operator: "execute"}}
		}},
		{"check JSON", func(c *domain.Configuration) {
			c.Steps[0].Success.Checks = []domain.Check{{Selector: c.Steps[0].Capture[0].Selector, Operator: domain.CompareEqual, Value: []byte("bad JSON")}}
		}},
		{"unused check value", func(c *domain.Configuration) {
			c.Steps[0].Success.Checks = []domain.Check{{Selector: c.Steps[0].Capture[0].Selector, Operator: domain.ComparePresent, Value: []byte("null")}}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := configuration()
			test.change(&input)
			_, err := service.Save(t.Context(), 1, input)
			var invalid *domain.ValidationError
			if !errors.Is(err, domain.ErrInvalidInput) || !errors.As(err, &invalid) || invalid.Field == "" || invalid.Cause == nil || strings.Contains(err.Error(), "private-test-value") {
				t.Fatalf("invalid configuration error lost its contract: %v", err)
			}
		})
	}
	for _, operation := range []func() error{
		func() error { _, err := service.Save(t.Context(), 0, configuration()); return err },
		func() error { _, err := service.GetByProviderID(t.Context(), 0); return err },
		func() error { _, err := service.Delete(t.Context(), 0); return err },
		func() error {
			_, err := (services.Collection{}).GetByProviderIDs(t.Context(), []int64{1, -1})
			return err
		},
	} {
		if err := operation(); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("invalid provider identity reached storage: %v", err)
		}
	}
}
