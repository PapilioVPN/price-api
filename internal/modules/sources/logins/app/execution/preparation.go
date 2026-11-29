package execution

import (
	"errors"
	"text/template"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
)

type capture struct {
	name     string
	required bool
	selector selector
}

type step struct {
	code     string
	request  *httpconfig.PreparedRequest
	whenStep string
	when     *condition
	success  condition
	captures []capture
}

type plan struct {
	version time.Time
	steps   []step
	outputs map[string]*template.Template
}

// Preparation completes before the first network request; plans contain no execution state.
func prepare(input domain.Login) (*plan, error) {
	result := &plan{version: input.UpdatedAt, outputs: make(map[string]*template.Template, len(input.Outputs))}
	if len(input.Steps) == 0 || len(input.Outputs) == 0 {
		return nil, errors.New("login steps and outputs are required")
	}
	for _, input := range input.Steps {
		item, err := prepareStep(input)
		if err != nil {
			return nil, &domain.StepError{Step: input.Code, Operation: "prepare configuration", Cause: err}
		}
		result.steps = append(result.steps, item)
	}
	for name, value := range input.Outputs {
		parsed, err := httpconfig.ParseTemplate(value)
		if err != nil {
			return nil, stepError("outputs", "prepare credential template", err)
		}
		result.outputs[name] = parsed
	}
	return result, nil
}

func prepareStep(input domain.Step) (step, error) {
	item := step{code: input.Code}
	var err error
	if item.request, err = httpconfig.PrepareRequest(input.Request); err != nil {
		return step{}, err
	}
	if item.success, err = prepareCondition(input.Success); err != nil {
		return step{}, err
	}
	if input.When != nil {
		matched, err := prepareCondition(input.When.Match)
		if err != nil {
			return step{}, err
		}
		item.whenStep, item.when = input.When.Step, &matched
	}
	for _, input := range input.Capture {
		selected, err := prepareSelector(input.Selector)
		if err != nil {
			return step{}, err
		}
		item.captures = append(item.captures, capture{name: input.Name, required: input.Required, selector: selected})
	}
	return item, nil
}
