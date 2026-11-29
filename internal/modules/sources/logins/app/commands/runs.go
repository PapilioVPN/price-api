package commands

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
)

type RunQueue interface {
	Enqueue(context.Context, int64) (domain.Run, error)
}

// Runs validates manual requests before publishing; workers read configuration again at execution.
type Runs struct {
	Configurations services.Single
	Queue          RunQueue
}

func (s Runs) Create(ctx context.Context, providerID int64) (domain.Run, error) {
	configuration, err := s.Configurations.GetByProviderID(ctx, providerID)
	if err != nil {
		return domain.Run{}, err
	}
	if !configuration.IsActive {
		return domain.Run{}, domain.ErrInactive
	}
	return s.Queue.Enqueue(ctx, providerID)
}
