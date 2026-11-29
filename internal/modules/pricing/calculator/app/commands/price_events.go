package commands

import (
	"context"
	"errors"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
)

// PriceEvents describes the two explicit consumers of successfully stored asset prices.
type PriceEvents interface {
	PublishPriceSaved(context.Context, string) (domain.Run, error)
	PublishPricesSaved(context.Context, []string) (domain.Run, error)
	PublishDerivationSourceSaved(context.Context, string) (domain.Run, error)
	PublishDerivationSourcesSaved(context.Context, []string) (domain.Run, error)
}

// PricePublisher persists outgoing snapshots after the final cache write.
type PricePublisher interface {
	PublishPrice(context.Context, domain.Result) error
	PublishPrices(context.Context, []domain.Result) error
}

// SavedEvents retains accepted message identities even if a later submission fails.
type SavedEvents struct{ BubbleTaskID, DerivationTaskID string }

// PublishPrice runs after cache persistence. Partial publication does not roll back prices.
func PublishPrice(ctx context.Context, events PriceEvents, publisher PricePublisher, result domain.Result) (SavedEvents, error) {
	var receipt SavedEvents
	if result.Status != domain.StatusSuccess {
		return receipt, nil
	}
	var publicationErr error
	if publisher != nil {
		publicationErr = publisher.PublishPrice(ctx, result)
	}
	bubble, err := events.PublishPriceSaved(ctx, result.AssetCode)
	receipt.BubbleTaskID = bubble.ID
	publicationErr = errors.Join(publicationErr, err)
	derivation, err := events.PublishDerivationSourceSaved(ctx, result.AssetCode)
	receipt.DerivationTaskID = derivation.ID
	return receipt, errors.Join(publicationErr, err)
}
func PublishPrices(ctx context.Context, events PriceEvents, publisher PricePublisher, results []domain.Result) (SavedEvents, error) {
	codes := make([]string, 0, len(results))
	seen := map[string]bool{}
	successful := make([]domain.Result, 0, len(results))
	for _, result := range results {
		if result.Status == domain.StatusSuccess && !seen[result.AssetCode] {
			seen[result.AssetCode] = true
			codes = append(codes, result.AssetCode)
			successful = append(successful, result)
		}
	}
	var receipt SavedEvents
	if len(codes) == 0 {
		return receipt, nil
	}
	var publicationErr error
	if publisher != nil {
		publicationErr = publisher.PublishPrices(ctx, successful)
	}
	bubble, err := events.PublishPricesSaved(ctx, codes)
	receipt.BubbleTaskID = bubble.ID
	publicationErr = errors.Join(publicationErr, err)
	derivation, err := events.PublishDerivationSourcesSaved(ctx, codes)
	receipt.DerivationTaskID = derivation.ID
	return receipt, errors.Join(publicationErr, err)
}
