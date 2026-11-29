package asynq

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
)

type entry struct {
	id       string
	interval time.Duration
}

// Schedule keeps each asset's native entry handle. It never polls configuration
// or enqueues ticks itself; Asynq owns both the clock and task delivery.
type Schedule struct {
	Scheduler *asynq.Scheduler
	Policy    Client
	mu        sync.Mutex
	entries   map[int64]entry
}

func (s *Schedule) Reschedule(value settingsdomain.AssetSettings) error {
	if value.AssetID <= 0 || value.IsActive && (value.Interval < time.Second || value.Interval%time.Second != 0) {
		return domain.ErrInvalidInput
	}
	payload, err := json.Marshal(SinglePayload{AssetID: value.AssetID})
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	previous, found := s.entries[value.AssetID]
	if value.IsActive && found && previous.interval == value.Interval {
		return nil
	}
	if found {
		if err := s.Scheduler.Unregister(previous.id); err != nil {
			return err
		}
		delete(s.entries, value.AssetID)
	}
	if !value.IsActive {
		return nil
	}
	id, err := s.Scheduler.Register("@every "+value.Interval.String(), asynq.NewTask(TypeScheduled, payload), s.Policy.options()...)
	if err != nil {
		return err
	}
	if s.entries == nil {
		s.entries = make(map[int64]entry)
	}
	s.entries[value.AssetID] = entry{id: id, interval: value.Interval}
	return nil
}

func (s *Schedule) Remove(assetID int64) error {
	return s.Reschedule(settingsdomain.AssetSettings{AssetID: assetID})
}
