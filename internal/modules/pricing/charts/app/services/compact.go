package services

import (
	"context"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
)

type CompactionStore interface {
	CompactAssets(context.Context, domain.Compaction) (domain.CompactionResult, error)
	CompactSources(context.Context, domain.Compaction) (domain.CompactionResult, error)
}

// Compact preserves complete UTC hours/months at retention boundaries. Each
// native set operation commits its replacement and deletion together; retries
// merge by actual sample times and never discard an existing extreme.
type Compact struct {
	Store        CompactionStore
	BaseInterval time.Duration
	MinuteKeep   time.Duration
	HourKeep     time.Duration
	BatchSize    int64
}

type CompactionResult struct {
	AssetHours   domain.CompactionResult `json:"asset_hours"`
	SourceHours  domain.CompactionResult `json:"source_hours"`
	AssetMonths  domain.CompactionResult `json:"asset_months"`
	SourceMonths domain.CompactionResult `json:"source_months"`
}

func (c Compact) Run(ctx context.Context, at time.Time) (CompactionResult, error) {
	var result CompactionResult
	hourCutoff := at.UTC().Add(-c.MinuteKeep).Truncate(time.Hour)
	monthCutoff := at.UTC().Add(-c.HourKeep)
	monthCutoff = time.Date(monthCutoff.Year(), monthCutoff.Month(), 1, 0, 0, 0, 0, time.UTC)
	input := domain.Compaction{SourceSeconds: int64(c.BaseInterval / time.Second), TargetSeconds: domain.HourSeconds,
		Before: hourCutoff.UnixMilli(), Limit: c.BatchSize}
	var err error
	if result.AssetHours, err = c.Store.CompactAssets(ctx, input); err != nil {
		return result, err
	}
	if result.SourceHours, err = c.Store.CompactSources(ctx, input); err != nil {
		return result, err
	}
	input.SourceSeconds, input.TargetSeconds, input.Before = domain.HourSeconds, 0, monthCutoff.UnixMilli()
	if result.AssetMonths, err = c.Store.CompactAssets(ctx, input); err != nil {
		return result, err
	}
	result.SourceMonths, err = c.Store.CompactSources(ctx, input)
	return result, err
}
