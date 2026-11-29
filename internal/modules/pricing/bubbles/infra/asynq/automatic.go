package asynq

import (
	"context"
	"encoding/json"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	"github.com/hibiken/asynq"
)

const (
	TypeAutomaticSingle     = "pricing:bubbles:automatic-single"
	TypeAutomaticCollection = "pricing:bubbles:automatic-collection"
)

func (c Client) EnqueueAutomatic(ctx context.Context, code string) (domain.Run, error) {
	data, err := json.Marshal(SinglePayload{BubbleCode: code})
	if err != nil {
		return domain.Run{}, err
	}
	return c.enqueue(ctx, asynq.NewTask(TypeAutomaticSingle, data))
}

func (c Client) EnqueueAutomaticMany(ctx context.Context, codes []string) (domain.Run, error) {
	data, err := json.Marshal(CollectionPayload{BubbleCodes: codes})
	if err != nil {
		return domain.Run{}, err
	}
	return c.enqueue(ctx, asynq.NewTask(TypeAutomaticCollection, data))
}
