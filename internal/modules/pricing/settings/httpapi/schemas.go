// Package httpapi exposes pricing settings through explicit HTTP contracts.
package httpapi

import (
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
)

// SaveRequest requires explicit mutable settings, including disabled activity.
// Intervals use duration strings rather than storage nanoseconds.
type SaveRequest struct {
	EngineEnabled        *bool  `json:"engine_enabled"`
	EngineInterval       string `json:"engine_interval"`
	MaxConcurrentFetches *int   `json:"max_concurrent_fetches"`
}

type AssetSaveRequest struct {
	IsActive        *bool                   `json:"is_active"`
	Interval        string                  `json:"interval"`
	Aggregation     domain.Aggregation      `json:"aggregation"`
	GroupPriorities *[]GroupPriorityRequest `json:"group_priorities"`
}

type GroupPriorityRequest struct {
	GroupCode string `json:"group_code"`
	Priority  *int32 `json:"priority"`
}

type SettingsResponse struct {
	EngineEnabled        bool      `json:"engine_enabled"`
	EngineInterval       string    `json:"engine_interval"`
	MaxConcurrentFetches int       `json:"max_concurrent_fetches"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
}

type AssetSettingsResponse struct {
	AssetID         int64                   `json:"asset_id"`
	IsActive        bool                    `json:"is_active"`
	Interval        string                  `json:"interval"`
	Aggregation     domain.Aggregation      `json:"aggregation"`
	GroupPriorities []GroupPriorityResponse `json:"group_priorities"`
	CreatedAt       time.Time               `json:"created_at"`
	UpdatedAt       time.Time               `json:"updated_at"`
}

type GroupPriorityResponse struct {
	GroupCode string `json:"group_code"`
	Priority  int32  `json:"priority"`
}

func settingsResponse(input domain.Settings) SettingsResponse {
	return SettingsResponse{EngineEnabled: input.EngineEnabled, EngineInterval: input.EngineInterval.String(),
		MaxConcurrentFetches: input.MaxConcurrentFetches, CreatedAt: input.CreatedAt, UpdatedAt: input.UpdatedAt}
}

func assetSettingsResponse(input domain.AssetSettings) AssetSettingsResponse {
	groups := make([]GroupPriorityResponse, len(input.GroupPriorities))
	for i, group := range input.GroupPriorities {
		groups[i] = GroupPriorityResponse{GroupCode: group.GroupCode, Priority: group.Priority}
	}
	return AssetSettingsResponse{AssetID: input.AssetID, IsActive: input.IsActive, Interval: input.Interval.String(),
		Aggregation: input.Aggregation, GroupPriorities: groups, CreatedAt: input.CreatedAt, UpdatedAt: input.UpdatedAt}
}

func assetSettingsResponses(inputs []domain.AssetSettings) []AssetSettingsResponse {
	items := make([]AssetSettingsResponse, len(inputs))
	for i, input := range inputs {
		items[i] = assetSettingsResponse(input)
	}
	return items
}
