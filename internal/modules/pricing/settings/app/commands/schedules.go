// Package commands applies committed settings changes to their native schedules.
package commands

import (
	"context"
	"errors"
	"fmt"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

type EngineScheduler interface {
	Reschedule(domain.Settings) error
}

type AssetScheduler interface {
	Reschedule(domain.AssetSettings) error
	Remove(int64) error
}

// Engine uses the pool-backed settings service. Its write commits before native
// scheduling changes; a scheduling failure does not undo committed settings.
type Engine struct {
	Settings services.Single
	Schedule EngineScheduler
}

func (c Engine) Save(ctx context.Context, input domain.Configuration) (domain.Settings, error) {
	value, err := c.Settings.Save(ctx, input)
	if err != nil {
		return value, err
	}
	if err := c.Schedule.Reschedule(value); err != nil {
		return value, fmt.Errorf("settings saved but engine rescheduling failed: %w", err)
	}
	return value, nil
}

// Asset coordinates one committed asset-settings write, cache invalidation and its schedule.
// The storage service remains usable inside explicit caller-owned transactions.
type Asset struct {
	Settings       services.AssetSingle
	Schedule       AssetScheduler
	Configurations cache.Forgetter
}

func (c Asset) Save(ctx context.Context, id int64, input domain.AssetConfiguration) (domain.AssetSettings, error) {
	value, err := c.Settings.Save(ctx, id, input)
	if err != nil {
		return value, err
	}
	value, forgetErr := cache.AfterWrite(ctx, c.Configurations, value, nil)
	if err := c.Schedule.Reschedule(value); err != nil {
		return value, errors.Join(forgetErr, fmt.Errorf("settings saved but asset rescheduling failed: %w", err))
	}
	return value, forgetErr
}

func (c Asset) Delete(ctx context.Context, id int64) (domain.AssetSettings, error) {
	value, err := c.Settings.Delete(ctx, id)
	if err != nil {
		return value, err
	}
	value, forgetErr := cache.AfterWrite(ctx, c.Configurations, value, nil)
	if err := c.Schedule.Remove(id); err != nil {
		return value, errors.Join(forgetErr, fmt.Errorf("settings deleted but asset schedule removal failed: %w", err))
	}
	return value, forgetErr
}
