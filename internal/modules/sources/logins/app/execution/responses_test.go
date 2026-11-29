package execution

import (
	"encoding/json"
	"testing"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
)

func TestResponseConditionsPreserveMissingNullAndJSONTypes(t *testing.T) {
	for _, test := range []struct {
		name, body string
		operator   domain.Comparison
		expected   string
		want       bool
	}{
		{"absent", `{}`, domain.CompareAbsentOrNull, "", true},
		{"null", `{"value":null}`, domain.CompareAbsentOrNull, "", true},
		{"present null", `{"value":null}`, domain.ComparePresent, "", true},
		{"missing not equal", `{}`, domain.CompareNotEqual, `1`, false},
		{"null equality", `{"value":null}`, domain.CompareEqual, `null`, true},
		{"typed string", `{"value":"1"}`, domain.CompareEqual, `1`, false},
		{"boolean", `{"value":true}`, domain.CompareEqual, `true`, true},
		{"numeric equality", `{"value":1.0}`, domain.CompareEqual, `1`, true},
		{"large integer", `{"value":9007199254740993}`, domain.CompareEqual, `9007199254740993`, true},
		{"distinct large integers", `{"value":9007199254740993}`, domain.CompareEqual, `9007199254740992`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			condition, err := prepareCondition(domain.ResponseCondition{StatusCodes: []int{200, 201}, Checks: []domain.Check{{
				Selector: domain.Selector{Source: domain.ValueJSONPath, Path: "$.value"}, Operator: test.operator, Value: json.RawMessage(test.expected)}}})
			if err != nil {
				t.Fatal(err)
			}
			got, err := condition.matches(&response{Response: domain.Response{StatusCode: 200, Body: []byte(test.body)}})
			if err != nil || got != test.want {
				t.Fatalf("match=%v want=%v error=%v", got, test.want, err)
			}
			if got, err := condition.matches(&response{Response: domain.Response{StatusCode: 401, Body: []byte("not-json")}}); err != nil || got {
				t.Fatal("status mismatch did not short-circuit content checks")
			}
		})
	}
	condition, err := prepareCondition(domain.ResponseCondition{Checks: []domain.Check{{Selector: domain.Selector{Source: domain.ValueJSONPath, Path: "$.value"}, Operator: domain.CompareAbsentOrNull}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := condition.matches(&response{Response: domain.Response{Body: []byte("not-json")}}); err == nil {
		t.Fatal("malformed response was treated as missing data")
	}
}
