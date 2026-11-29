package domain

import derivationdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"

// DerivationTrace retains the exact definition and cached source snapshot used
// to produce an asset price. Source keeps its original amounts, observation
// time and complete provenance; it is never recalculated while reading it.
type DerivationTrace struct {
	Configuration derivationdomain.Derivation
	Source        *Result
}
