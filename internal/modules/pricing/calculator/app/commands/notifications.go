package commands

import (
	"context"
	"errors"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/queries"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
)

type PriceUpdates interface {
	PublishUpdate(context.Context, domain.PriceUpdate) error
	PublishUpdates(context.Context, []domain.PriceUpdate) error
}

// Notifications sends the committed snapshot independently to durable Bridge
// delivery and live sockets. A failure in one does not prevent the other attempt.
type Notifications struct {
	Bridge  PricePublisher
	Updates PriceUpdates
	Catalog queries.PublicCatalog
}

func (n Notifications) PublishPrice(ctx context.Context, result domain.Result) error {
	var liveErr error
	if n.Updates != nil {
		visible, err := n.Catalog.Exists(ctx, result.AssetCode)
		liveErr = err
		if err == nil {
			liveErr = n.Updates.PublishUpdate(ctx, domain.PriceUpdate{Result: result, Public: visible})
		}
	}
	return errors.Join(liveErr, n.Bridge.PublishPrice(ctx, result))
}

func (n Notifications) PublishPrices(ctx context.Context, results []domain.Result) error {
	if len(results) == 0 {
		return nil
	}
	var liveErr error
	if n.Updates != nil {
		codes, err := n.Catalog.Codes(ctx)
		liveErr = err
		if err == nil {
			visible := make(map[string]bool, len(codes))
			for _, code := range codes {
				visible[code] = true
			}
			updates := make([]domain.PriceUpdate, len(results))
			for i, result := range results {
				updates[i] = domain.PriceUpdate{Result: result, Public: visible[result.AssetCode]}
			}
			liveErr = n.Updates.PublishUpdates(ctx, updates)
		}
	}
	return errors.Join(liveErr, n.Bridge.PublishPrices(ctx, results))
}
