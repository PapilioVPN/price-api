package calculation

import (
	"sync"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
)

// Preparer keeps one immutable plan per symbol, replacing it when its exact
// configuration changes. Rates and quote amounts are never retained here.
type Preparer struct{ plans sync.Map }

func (p *Preparer) Prepare(policy domain.Conversion) (*Converter, error) {
	if value, ok := p.plans.Load(policy.SymbolCode); ok {
		prepared := value.(*Converter)
		if prepared.policy == policy {
			return prepared, nil
		}
	}
	prepared, err := Prepare(policy)
	if err != nil {
		return nil, err
	}
	p.plans.Store(policy.SymbolCode, prepared)
	return prepared, nil
}
