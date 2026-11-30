package tasks

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
)

func publishPrice(ctx context.Context, events calculatorqueue.Client, publisher services.PricePublisher, result domain.Result) (string, string, error) {
	receipt, err := services.PublishPrice(ctx, events, publisher, result)
	return receipt.BubbleTaskID, receipt.DerivationTaskID, err
}
func publishPrices(ctx context.Context, events calculatorqueue.Client, publisher services.PricePublisher, results []domain.Result) (string, string, error) {
	receipt, err := services.PublishPrices(ctx, events, publisher, results)
	return receipt.BubbleTaskID, receipt.DerivationTaskID, err
}
