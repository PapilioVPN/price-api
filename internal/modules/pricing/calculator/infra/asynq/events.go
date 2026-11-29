package asynq

import (
	"context"
	"encoding/json"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
)

const (
	TypePriceSaved             = "pricing:calculator:price-saved"
	TypePricesSaved            = "pricing:calculator:prices-saved"
	TypeDerivationSourceSaved  = "pricing:calculator:derivation-source-saved"
	TypeDerivationSourcesSaved = "pricing:calculator:derivation-sources-saved"
)

// Saved-price events carry identities only. Consumers read the latest saved
// values, rather than replaying prices or configuration embedded in an event.
type PriceSavedPayload struct {
	AssetCode string `json:"asset_code"`
}
type PricesSavedPayload struct {
	AssetCodes []string `json:"asset_codes"`
}

func (c Client) PublishPriceSaved(ctx context.Context, code string) (domain.Run, error) {
	data, err := json.Marshal(PriceSavedPayload{AssetCode: code})
	if err != nil {
		return domain.Run{}, err
	}
	return c.enqueue(ctx, asynq.NewTask(TypePriceSaved, data))
}

func (c Client) PublishPricesSaved(ctx context.Context, codes []string) (domain.Run, error) {
	data, err := json.Marshal(PricesSavedPayload{AssetCodes: codes})
	if err != nil {
		return domain.Run{}, err
	}
	return c.enqueue(ctx, asynq.NewTask(TypePricesSaved, data))
}

// Separate native messages give each saved-price consumer its own execution and retry.
func (c Client) PublishDerivationSourceSaved(ctx context.Context, code string) (domain.Run, error) {
	data, err := json.Marshal(PriceSavedPayload{AssetCode: code})
	if err != nil {
		return domain.Run{}, err
	}
	return c.enqueue(ctx, asynq.NewTask(TypeDerivationSourceSaved, data))
}
func (c Client) PublishDerivationSourcesSaved(ctx context.Context, codes []string) (domain.Run, error) {
	data, err := json.Marshal(PricesSavedPayload{AssetCodes: codes})
	if err != nil {
		return domain.Run{}, err
	}
	return c.enqueue(ctx, asynq.NewTask(TypeDerivationSourcesSaved, data))
}
