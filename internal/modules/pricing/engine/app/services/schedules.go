package services

import (
	"context"
	"errors"

	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
)

type ScheduleSettings interface {
	Get(context.Context) (settingsdomain.Settings, error)
}

type EngineScheduler interface {
	Reschedule(settingsdomain.Settings) error
}

// Schedules reads the initial engine interval once. Later committed changes
// reschedule directly without polling configuration.
type Schedules struct {
	Settings ScheduleSettings
	Schedule EngineScheduler
}

func (s Schedules) Load(ctx context.Context) error {
	value, err := s.Settings.Get(ctx)
	if errors.Is(err, settingsdomain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return &scheduleReadError{cause: err}
	}
	return s.Schedule.Reschedule(value)
}

type scheduleReadError struct{ cause error }

func (*scheduleReadError) Error() string   { return "engine scheduling settings could not be read" }
func (e *scheduleReadError) Unwrap() error { return e.cause }
