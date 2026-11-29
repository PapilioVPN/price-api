package services

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
)

func createInput() domain.CreateInput {
	body := `{"token":{{json .Credentials.token}}}`
	return domain.CreateInput{ProviderID: 1, Code: "QUOTES", Title: "دریافت قیمت", PollInterval: 5*time.Second + time.Nanosecond,
		Request: httpconfig.Request{Method: "POST", URL: "https://example.invalid/{{path .Credentials.username}}/quotes", Timeout: time.Second,
			Headers: http.Header{"Authorization": {"Bearer {{.Credentials.token}}"}, "Cookie": {"session={{.Credentials.session}}"},
				"Content-Type": {"application/json"}, "X-Value": {"one", "two"}},
			Query: url.Values{"market": {"gold", "silver"}, "token": {"{{.Credentials.token}}"}}, Body: &body},
	}
}

func assertInvalidField(t *testing.T, err error, field string) {
	t.Helper()
	var invalid *domain.ValidationError
	if !errors.Is(err, domain.ErrInvalidInput) || !errors.As(err, &invalid) || invalid.Field != field || invalid.Cause == nil {
		t.Fatalf("expected validation and native cause for %s: %v", field, err)
	}
	if strings.Contains(err.Error(), "private-test-value") {
		t.Fatal("validation error exposed request data")
	}
}

func TestFetcherCreateValidationBeforeStorage(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*domain.CreateInput)
		field  string
	}{
		{"missing provider", func(i *domain.CreateInput) { i.ProviderID = 0 }, "provider_id"},
		{"negative provider", func(i *domain.CreateInput) { i.ProviderID = -1 }, "provider_id"},
		{"blank code", func(i *domain.CreateInput) { i.Code = " \t" }, "code"},
		{"long code", func(i *domain.CreateInput) { i.Code = strings.Repeat("ط", 56) }, "code"},
		{"blank title", func(i *domain.CreateInput) { i.Title = "\n " }, "title"},
		{"long title", func(i *domain.CreateInput) { i.Title = strings.Repeat("ط", 56) }, "title"},
		{"null activity", func(i *domain.CreateInput) { i.IsActive.SetNull() }, "is_active"},
		{"missing interval", func(i *domain.CreateInput) { i.PollInterval = 0 }, "poll_interval"},
		{"negative interval", func(i *domain.CreateInput) { i.PollInterval = -time.Second }, "poll_interval"},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := createInput()
			test.change(&input)
			// Invalid input must return before touching the absent repository.
			_, err := (Single{}).Create(t.Context(), input)
			assertInvalidField(t, err, test.field)
		})
	}
	input := createInput()
	input.Title, input.Code = strings.Repeat("ط", 55), strings.Repeat("ط", 55)
	input.IsActive = nullable.NewNullableWithValue(false)
	input.PollInterval, input.Request.Timeout = time.Nanosecond, time.Nanosecond
	input.Request.Method = "REPORT"
	if err := validation.Create(input); err != nil {
		t.Fatalf("valid templates, custom method, Unicode or precise durations rejected: %v", err)
	}
}

func TestFetcherRequestValidationBeforeStorage(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*httpconfig.Request)
		field  string
	}{
		{"empty method", func(r *httpconfig.Request) { r.Method = "" }, "method"},
		{"invalid method", func(r *httpconfig.Request) { r.Method = "BAD METHOD" }, "method"},
		{"missing timeout", func(r *httpconfig.Request) { r.Timeout = 0 }, "timeout"},
		{"negative timeout", func(r *httpconfig.Request) { r.Timeout = -time.Second }, "timeout"},
		{"empty URL", func(r *httpconfig.Request) { r.URL = "" }, "url"},
		{"blank URL", func(r *httpconfig.Request) { r.URL = " \n" }, "url"},
		{"relative URL", func(r *httpconfig.Request) { r.URL = "/quotes" }, "url"},
		{"URL protocol", func(r *httpconfig.Request) { r.URL = "file:///private-test-value" }, "url"},
		{"malformed URL", func(r *httpconfig.Request) { r.URL = "https://[invalid" }, "url"},
		{"URL template", func(r *httpconfig.Request) { r.URL = "{{unsupported .Credentials.token}}private-test-value" }, "url"},
		{"header name", func(r *httpconfig.Request) { r.Headers = http.Header{"bad header": {"value"}} }, "headers"},
		{"header value", func(r *httpconfig.Request) {
			r.Headers = http.Header{"X-Value": {"private-test-value\r\nInjected: true"}}
		}, "headers"},
		{"header template", func(r *httpconfig.Request) { r.Headers = http.Header{"X-Value": {"{{unsupported}}private-test-value"}} }, "headers"},
		{"query template", func(r *httpconfig.Request) { r.Query = url.Values{"token": {"{{unsupported}}private-test-value"}} }, "query"},
		{"body template", func(r *httpconfig.Request) { value := "{{unsupported}}private-test-value"; r.Body = &value }, "body"},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := createInput()
			test.change(&input.Request)
			_, err := (Single{}).Create(t.Context(), input)
			assertInvalidField(t, err, "request."+test.field)
			_, err = (Single{}).Update(t.Context(), 1, domain.Changes{Request: nullable.NewNullableWithValue(input.Request)})
			assertInvalidField(t, err, "request."+test.field)
		})
	}
}

func TestFetcherPatchAndReadValidationBeforeStorage(t *testing.T) {
	for _, test := range []struct {
		changes domain.Changes
		field   string
	}{
		{domain.Changes{}, "changes"},
		{domain.Changes{Title: nullable.NewNullNullable[string]()}, "title"},
		{domain.Changes{Title: nullable.NewNullableWithValue(" ")}, "title"},
		{domain.Changes{IsActive: nullable.NewNullNullable[bool]()}, "is_active"},
		{domain.Changes{Request: nullable.NewNullNullable[httpconfig.Request]()}, "request"},
		{domain.Changes{PollInterval: nullable.NewNullNullable[time.Duration]()}, "poll_interval"},
		{domain.Changes{PollInterval: nullable.NewNullableWithValue(time.Duration(0))}, "poll_interval"},
		{domain.Changes{PollInterval: nullable.NewNullableWithValue(-time.Second)}, "poll_interval"},
	} {
		_, err := (Single{}).Update(t.Context(), 1, test.changes)
		assertInvalidField(t, err, test.field)
	}
	for _, changes := range []domain.Changes{
		{IsActive: nullable.NewNullableWithValue(false)},
		{PollInterval: nullable.NewNullableWithValue(time.Nanosecond)},
		{Request: nullable.NewNullableWithValue(httpconfig.Request{Method: "GET", URL: "https://example.invalid/quotes", Timeout: time.Second})},
	} {
		if err := validation.Changes(changes); err != nil {
			t.Fatalf("valid supplied fields rejected: %v", err)
		}
	}
	ctx, invalidProvider := context.Background(), int64(0)
	for _, test := range []struct {
		field string
		call  func() error
	}{
		{"id", func() error { _, err := (Single{}).GetByID(ctx, 0); return err }},
		{"code", func() error { _, err := (Single{}).GetByCode(ctx, " "); return err }},
		{"id", func() error { _, err := (Single{}).Update(ctx, -1, domain.Changes{}); return err }},
		{"id", func() error { _, err := (Single{}).Delete(ctx, 0); return err }},
		{"ids", func() error { _, err := (Collection{}).GetByIDs(ctx, []int64{1, 0}); return err }},
		{"codes", func() error { _, err := (Collection{}).GetByCodes(ctx, []string{"QUOTES", " "}); return err }},
		{"provider_id", func() error { _, err := (Collection{}).GetByProviderID(ctx, 0); return err }},
		{"provider_ids", func() error { _, err := (Collection{}).GetByProviderIDs(ctx, []int64{1, -1}); return err }},
		{"per_page", func() error { _, err := (Collection{}).List(ctx, domain.ListInput{Page: 1}); return err }},
		{"page", func() error { _, err := (Collection{}).List(ctx, domain.ListInput{Page: 0, PerPage: 1}); return err }},
		{"page", func() error {
			_, err := (Collection{}).List(ctx, domain.ListInput{Page: math.MaxInt, PerPage: 2})
			return err
		}},
		{"provider_id", func() error {
			_, err := (Collection{}).List(ctx, domain.ListInput{Page: 1, PerPage: 1, ProviderID: &invalidProvider})
			return err
		}},
	} {
		assertInvalidField(t, test.call(), test.field)
	}
}
