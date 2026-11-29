package postgres

import (
	"context"
	_ "embed"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/jackc/pgx/v5"
)

//go:embed queries/get_schedules.sql
var getSchedulesSQL string

//go:embed queries/has_schedule.sql
var hasScheduleSQL string

// GetSchedules materializes all eligible intervals in one read, without loading
// symbols, conversions or source definitions. No rows escape this phase.
func (r Repository) GetSchedules(ctx context.Context) ([]domain.Schedule, error) {
	rows, err := r.DB.Query(ctx, getSchedulesSQL)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Schedule, error) {
		var value domain.Schedule
		err := row.Scan(&value.AssetID, &value.Interval)
		return value, err
	})
}

// HasSchedule distinguishes a temporarily inactive catalog asset from a removed
// settings record after a queued tick found no eligible calculation input.
func (r Repository) HasSchedule(ctx context.Context, assetID int64) (bool, error) {
	var found bool
	err := r.DB.QueryRow(ctx, hasScheduleSQL, assetID).Scan(&found)
	return found, err
}
