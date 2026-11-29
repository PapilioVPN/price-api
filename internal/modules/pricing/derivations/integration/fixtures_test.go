//go:build integration

package integration_test

import (
	"encoding/json"
	"time"

	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	"github.com/PapilioVPN/price-api/internal/shared/money"
)

func configuration() domain.ExecutionConfiguration {
	return domain.ExecutionConfiguration{AssetID: 2, Configuration: domain.Derivation{AssetCode: "MAZANE18", SourceAssetCode: "GOLD18",
		Multiplier: "4.331802", Divisor: "1", RoundingIncrement: 1000, CreatedAt: time.Unix(3, 0).UTC(), UpdatedAt: time.Unix(4, 0).UTC()}}
}

func source() pricedomain.Result {
	return pricedomain.Result{RunID: "source-run", AssetID: 1, AssetCode: "GOLD18", Currency: "rial", Status: pricedomain.StatusSuccess,
		CalculatedAt: time.Unix(2, 0).UTC(), ObservedAt: time.Unix(1, 0).UTC(),
		Amounts: money.Amounts{Price: new(int64(10000000)), BuyPrice: new(int64(0)), SellPrice: new(int64(12000000)), Fee: new(int64(-1000))},
		Decisions: []pricedomain.QuoteDecision{{Reason: pricedomain.ReasonSelected,
			Quote: enginedomain.Quote{Fields: enginedomain.Fields{Price: &enginedomain.FieldResult{Raw: json.RawMessage(`10000000.99`)}}}}}}
}
