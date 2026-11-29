// Package validation checks application inputs without storage or transport I/O.
package validation

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/go-playground/validator/v10"
	"github.com/go-playground/validator/v10/non-standard/validators"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
)

var inputValidator = newInputValidator()

func newInputValidator() *validator.Validate {
	v := validator.New()
	if err := v.RegisterValidation("notblank", validators.NotBlank); err != nil {
		panic(err)
	}
	return v
}

func invalid(field string, err error) error { return &domain.ValidationError{Field: field, Cause: err} }

func checkField[T any](field string, value T, rules string) error {
	if err := inputValidator.Var(value, rules); err != nil {
		return invalid(field, err)
	}
	return nil
}

// Configuration checks declarations only. Preparing executable requests/paths belongs to the pipeline.
func Configuration(input domain.Configuration) error {
	if err := checkField("steps", input.Steps, "min=1"); err != nil {
		return err
	}
	if err := checkField("outputs", input.Outputs, "min=1"); err != nil {
		return err
	}
	seen := make(map[string]bool, len(input.Steps))
	for i, step := range input.Steps {
		field := fmt.Sprintf("steps[%d]", i)
		if strings.TrimSpace(step.Code) == "" || seen[step.Code] {
			return invalid(field+".code", errors.New("step codes must be nonblank and unique"))
		}
		if step.When != nil {
			if !seen[step.When.Step] {
				return invalid(field+".when.step", errors.New("condition must reference an earlier step"))
			}
			if err := validateCondition(field+".when", step.When.Match); err != nil {
				return err
			}
		}
		if requestField, err := httpconfig.Validate(step.Request); err != nil {
			return invalid(field+".request."+requestField, err)
		}
		if err := validateCondition(field+".success", step.Success); err != nil {
			return err
		}
		captures := make(map[string]bool, len(step.Capture))
		for j, capture := range step.Capture {
			path := fmt.Sprintf("%s.capture[%d]", field, j)
			if strings.TrimSpace(capture.Name) == "" || captures[capture.Name] {
				return invalid(path+".name", errors.New("capture names must be nonblank and unique within a step"))
			}
			if err := validateSelector(path+".selector", capture.Selector); err != nil {
				return err
			}
			captures[capture.Name] = true
		}
		seen[step.Code] = true
	}
	for name, value := range input.Outputs {
		if strings.TrimSpace(name) == "" {
			return invalid("outputs", errors.New("output names must be nonblank"))
		}
		if err := validateTemplate("outputs."+name, value); err != nil {
			return err
		}
	}
	if input.AutoLogin.Enabled && !input.AutoLogin.OnMissingCredentials && len(input.AutoLogin.Triggers) == 0 {
		return invalid("auto_login", errors.New("automatic login requires a trigger"))
	}
	for i, condition := range input.AutoLogin.Triggers {
		if err := validateCondition(fmt.Sprintf("auto_login.triggers[%d]", i), condition); err != nil {
			return err
		}
	}
	return nil
}

func validateSelector(field string, selector domain.Selector) error {
	if err := checkField(field+".source", selector.Source, "oneof=json_path xpath header cookie"); err != nil {
		return err
	}
	return checkField(field+".path", selector.Path, "required,notblank")
}

func validateCondition(field string, condition domain.ResponseCondition) error {
	if len(condition.StatusCodes) == 0 && len(condition.Checks) == 0 {
		return invalid(field, errors.New("response condition is empty"))
	}
	if err := checkField(field+".status_codes", condition.StatusCodes, "dive,min=100,max=599"); err != nil {
		return err
	}
	for i, check := range condition.Checks {
		path := fmt.Sprintf("%s.checks[%d]", field, i)
		if err := validateSelector(path+".selector", check.Selector); err != nil {
			return err
		}
		switch check.Operator {
		case domain.CompareEqual, domain.CompareNotEqual:
			if !json.Valid(check.Value) {
				return invalid(path+".value", errors.New("valid JSON is required"))
			}
		case domain.ComparePresent, domain.CompareAbsentOrNull:
			if len(check.Value) != 0 {
				return invalid(path+".value", errors.New("presence checks do not take a value"))
			}
		default:
			return invalid(path+".operator", errors.New("unsupported comparison"))
		}
	}
	return nil
}

func validateTemplate(field, value string) error {
	_, err := httpconfig.ParseTemplate(value)
	if err != nil {
		return invalid(field, err)
	}
	return nil
}

// IDs checks a set of positive identities, allowing an empty set.
func IDs(field string, value []int64) error { return checkField(field, value, "dive,gt=0") }

// ID checks a positive record identity.
func ID(field string, value int64) error { return checkField(field, value, "gt=0") }
