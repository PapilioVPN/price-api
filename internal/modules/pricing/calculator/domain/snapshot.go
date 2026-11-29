package domain

import (
	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/shared/money"
)

// PriceSnapshot is the small read projection of an unchanged cached Result.
// Diagnostic provenance remains stored and available through the full reads.
type PriceSnapshot struct {
	AssetCode string
	Currency  symboldomain.Currency
	Amounts   money.Amounts
}
