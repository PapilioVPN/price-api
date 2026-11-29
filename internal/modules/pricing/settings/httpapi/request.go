package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func (r SaveRequest) configuration() (domain.Configuration, error) {
	if r.EngineEnabled == nil {
		return domain.Configuration{}, required("engine_enabled")
	}
	if r.MaxConcurrentFetches == nil {
		return domain.Configuration{}, required("max_concurrent_fetches")
	}
	interval, err := time.ParseDuration(r.EngineInterval)
	if err != nil {
		return domain.Configuration{}, &domain.ValidationError{Field: "engine_interval", Cause: err}
	}
	return domain.Configuration{EngineEnabled: *r.EngineEnabled, EngineInterval: interval,
		MaxConcurrentFetches: *r.MaxConcurrentFetches}, nil
}

func (r AssetSaveRequest) configuration(maxGroups int) (domain.AssetConfiguration, error) {
	if r.IsActive == nil {
		return domain.AssetConfiguration{}, required("is_active")
	}
	if r.GroupPriorities == nil {
		return domain.AssetConfiguration{}, required("group_priorities")
	}
	if len(*r.GroupPriorities) > maxGroups {
		return domain.AssetConfiguration{}, &domain.ValidationError{Field: "group_priorities", Cause: errors.New("group set exceeds the configured maximum")}
	}
	interval, err := time.ParseDuration(r.Interval)
	if err != nil {
		return domain.AssetConfiguration{}, &domain.ValidationError{Field: "interval", Cause: err}
	}
	groups := make([]domain.GroupPriority, len(*r.GroupPriorities))
	for i, group := range *r.GroupPriorities {
		if group.Priority == nil {
			return domain.AssetConfiguration{}, required(fmt.Sprintf("group_priorities[%d].priority", i))
		}
		groups[i] = domain.GroupPriority{GroupCode: group.GroupCode, Priority: *group.Priority}
	}
	return domain.AssetConfiguration{IsActive: *r.IsActive, Interval: interval,
		Aggregation: r.Aggregation, GroupPriorities: groups}, nil
}

func required(field string) error {
	return &domain.ValidationError{Field: field, Cause: errors.New("an explicit non-null value is required")}
}

func readID(w http.ResponseWriter, value string) (int64, bool) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		httpresponse.Invalid(w, "id", "Invalid asset ID")
		return 0, false
	}
	return id, true
}
