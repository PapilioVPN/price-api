package asynq

import (
	"sync"
	"time"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
)

// Schedule owns the native entry handle for the central engine schedule.
// The SDK owns timing and delivery; changes call Register/Unregister directly.
type Schedule struct {
	Scheduler *asynq.Scheduler
	Policy    Client
	mu        sync.Mutex
	entryID   string
	interval  time.Duration
}

func (s *Schedule) Reschedule(value settingsdomain.Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if value.EngineEnabled && (value.EngineInterval < time.Second || value.EngineInterval%time.Second != 0) {
		return domain.ErrInvalidInput
	}
	if value.EngineEnabled && s.entryID != "" && s.interval == value.EngineInterval {
		return nil
	}
	if s.entryID != "" {
		if err := s.Scheduler.Unregister(s.entryID); err != nil {
			return err
		}
		s.entryID = ""
	}
	if !value.EngineEnabled {
		return nil
	}
	id, err := s.Scheduler.Register("@every "+value.EngineInterval.String(),
		asynq.NewTask(TypeScheduled, []byte(`{}`)), s.Policy.options()...)
	if err != nil {
		return err
	}
	s.entryID, s.interval = id, value.EngineInterval
	return nil
}
