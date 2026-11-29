package tasks

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/commands"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
)

func publishPrice(ctx context.Context, events calculatorqueue.Client, publisher commands.PricePublisher, result domain.Result) (string, string, error) {
	receipt, err := commands.PublishPrice(ctx, events, publisher, result)
	return receipt.BubbleTaskID, receipt.DerivationTaskID, err
}
func publishPrices(ctx context.Context, events calculatorqueue.Client, publisher commands.PricePublisher, results []domain.Result) (string, string, error) {
	receipt, err := commands.PublishPrices(ctx, events, publisher, results)
	return receipt.BubbleTaskID, receipt.DerivationTaskID, err
}
