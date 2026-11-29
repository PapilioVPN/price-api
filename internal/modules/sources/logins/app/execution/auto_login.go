package execution

import (
	"errors"
	"sync"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
)

type autoPlan struct {
	version  time.Time
	triggers []condition
}

// AutoLoginMatcher reuses the same compiled response predicates as login steps.
// Preparation is immutable; parsing and matching remain local to each response.
type AutoLoginMatcher struct{ plans sync.Map }

func (m *AutoLoginMatcher) Match(input domain.RecoveryObservation) (bool, error) {
	if input.Rule == nil || !input.Rule.Enabled {
		m.plans.Delete(input.ProviderID)
		return false, nil
	}
	if input.Rule.OnMissingCredentials && input.MissingCredentials {
		return true, nil
	}
	if input.Response.StatusCode == 0 {
		return false, nil
	}
	plan, err := m.prepared(input)
	if err != nil {
		return false, stepError("auto_login", "prepare triggers", err)
	}
	response := &response{Response: input.Response}
	var failures error
	for _, trigger := range plan.triggers {
		matched, err := trigger.matches(response)
		if matched {
			return true, nil
		}
		failures = errors.Join(failures, err)
	}
	if failures != nil {
		return false, stepError("auto_login", "evaluate triggers", failures)
	}
	return false, nil
}

func (m *AutoLoginMatcher) prepared(input domain.RecoveryObservation) (*autoPlan, error) {
	if input.UpdatedAt != nil {
		if cached, ok := m.plans.Load(input.ProviderID); ok && cached.(*autoPlan).version.Equal(*input.UpdatedAt) {
			return cached.(*autoPlan), nil
		}
	}
	plan := &autoPlan{}
	for _, declaration := range input.Rule.Triggers {
		trigger, err := prepareCondition(declaration)
		if err != nil {
			return nil, err
		}
		plan.triggers = append(plan.triggers, trigger)
	}
	if input.UpdatedAt != nil {
		plan.version = *input.UpdatedAt
		m.plans.Store(input.ProviderID, plan)
	}
	return plan, nil
}
