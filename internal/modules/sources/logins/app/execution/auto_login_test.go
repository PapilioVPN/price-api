package execution_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/execution"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
)

func TestAutomaticLoginUsesConfiguredPredicatesAndRevision(t *testing.T) {
	matcher := &execution.AutoLoginMatcher{}
	revision := time.Now()
	input := domain.RecoveryObservation{ProviderID: 1, UpdatedAt: &revision,
		Rule:     &domain.AutoLogin{Enabled: true, Triggers: []domain.ResponseCondition{{StatusCodes: []int{401}}}},
		Response: domain.Response{StatusCode: 401}}
	if matched, err := matcher.Match(input); err != nil || !matched {
		t.Fatal("configured status did not match", err)
	}
	input.Response.StatusCode = 403
	if matched, err := matcher.Match(input); err != nil || matched {
		t.Fatal("unconfigured status matched", err)
	}
	revision = revision.Add(time.Second)
	input.Rule = &domain.AutoLogin{Enabled: true, Triggers: []domain.ResponseCondition{{StatusCodes: []int{200}, Checks: []domain.Check{{
		Selector: domain.Selector{Source: domain.ValueJSONPath, Path: "$.authenticated"}, Operator: domain.CompareEqual, Value: json.RawMessage(`false`),
	}}}}}
	input.Response = domain.Response{StatusCode: 200, Body: []byte(`{"authenticated":false}`)}
	if matched, err := matcher.Match(input); err != nil || !matched {
		t.Fatal("updated content rule did not match", err)
	}
	input.Response.Body = []byte(`{"authenticated":true}`)
	if matched, err := matcher.Match(input); err != nil || matched {
		t.Fatal("successful content requested login", err)
	}
	input.Response.Body = []byte(`not-json`)
	if _, err := matcher.Match(input); err == nil {
		t.Fatal("invalid response lost its parser error")
	}
	input.Response = domain.Response{}
	if matched, err := matcher.Match(input); err != nil || matched {
		t.Fatal("network failure requested login", err)
	}
	input.Rule.OnMissingCredentials, input.MissingCredentials = true, true
	if matched, err := matcher.Match(input); err != nil || !matched {
		t.Fatal("missing credentials did not request configured login", err)
	}
	input.Rule.Enabled = false
	if matched, err := matcher.Match(input); err != nil || matched {
		t.Fatal("disabled rule requested login", err)
	}
	input.Rule = nil
	if matched, err := matcher.Match(input); err != nil || matched {
		t.Fatal("missing login requested recovery", err)
	}
}

func TestAutomaticLoginResponseLocationsAndAlternativeTriggers(t *testing.T) {
	for _, test := range []struct {
		source   domain.ValueSource
		path     string
		response domain.Response
	}{
		{domain.ValueHeader, "X-Auth", domain.Response{StatusCode: 200, Headers: http.Header{"X-Auth": {"expired"}}}},
		{domain.ValueCookie, "auth", domain.Response{StatusCode: 200, Headers: http.Header{"Set-Cookie": {"auth=expired"}}}},
		{domain.ValueXPath, "/result/auth", domain.Response{StatusCode: 200, Body: []byte(`<result><auth>expired</auth></result>`)}},
	} {
		input := domain.RecoveryObservation{ProviderID: 1, Response: test.response, Rule: &domain.AutoLogin{Enabled: true,
			Triggers: []domain.ResponseCondition{{Checks: []domain.Check{{Selector: domain.Selector{Source: test.source, Path: test.path}, Operator: domain.CompareEqual, Value: json.RawMessage(`"expired"`)}}}}}}
		if matched, err := (&execution.AutoLoginMatcher{}).Match(input); err != nil || !matched {
			t.Fatal("response rule did not match", err)
		}
	}
	input := domain.RecoveryObservation{ProviderID: 1, Response: domain.Response{StatusCode: 401, Body: []byte(`bad-json`)},
		Rule: &domain.AutoLogin{Enabled: true, Triggers: []domain.ResponseCondition{
			{Checks: []domain.Check{{Selector: domain.Selector{Source: domain.ValueJSONPath, Path: "$.error"}, Operator: domain.ComparePresent}}}, {StatusCodes: []int{401}},
		}}}
	if matched, err := (&execution.AutoLoginMatcher{}).Match(input); err != nil || !matched {
		t.Fatal("matching alternative was lost to unrelated parser failure", err)
	}
}
