package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
)

type ScheduleRepository interface {
	GetSchedules(context.Context) ([]domain.Schedule, error)
}

type AssetScheduler interface {
	Reschedule(settingsdomain.AssetSettings) error
}

// Schedules loads the initial asset intervals in one materialized read before
// registering them. Subsequent changes reschedule from committed write results.
type Schedules struct {
	Repository ScheduleRepository
	Schedule   AssetScheduler
}

func (s Schedules) Load(ctx context.Context) error {
	values, err := s.Repository.GetSchedules(ctx)
	if err != nil {
		return &scheduleReadError{cause: err}
	}
	for _, value := range values {
		if err := s.Schedule.Reschedule(settingsdomain.AssetSettings{AssetID: value.AssetID, IsActive: true, Interval: value.Interval}); err != nil {
			return err
		}
	}
	return nil
}

type scheduleReadError struct{ cause error }

func (*scheduleReadError) Error() string   { return "calculator scheduling settings could not be read" }
func (e *scheduleReadError) Unwrap() error { return e.cause }
