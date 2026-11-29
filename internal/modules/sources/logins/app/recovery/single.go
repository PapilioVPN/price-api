// Package recovery requests configured automatic login after source observations
// have been persisted. It owns no HTTP, SQL or custom retry mechanism.
package recovery

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/execution"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
)

type SingleQueue interface {
	EnqueueAutomatic(context.Context, int64) (domain.Run, error)
}

type Single struct {
	Matcher *execution.AutoLoginMatcher
	Queue   SingleQueue
}

func (s Single) Request(ctx context.Context, input domain.RecoveryObservation) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	matched, err := s.Matcher.Match(input)
	if err != nil || !matched {
		return false, err
	}
	_, err = s.Queue.EnqueueAutomatic(ctx, input.ProviderID)
	return err == nil, err
}
