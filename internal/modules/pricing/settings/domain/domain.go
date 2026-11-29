// Package domain defines editable pricing settings independently of scheduling and storage.
package domain

import "time"

// Settings is the system-wide pricing configuration. EngineInterval controls the
// single schedule that requests all eligible fetchers; it has no implicit default.
// Connection settings, queue configuration and task retention remain in config.yml.
type Settings struct {
	EngineEnabled        bool
	EngineInterval       time.Duration
	MaxConcurrentFetches int
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// AssetSettings controls one asset's calculator schedule, which reads cached
// source quotes and never schedules another HTTP fetch. AssetID identifies the
// catalog record; it does not move pricing behavior into the catalog module.
type AssetSettings struct {
	AssetID         int64
	IsActive        bool // Enables this calculator schedule, independently of catalog activity.
	Interval        time.Duration
	Aggregation     Aggregation
	GroupPriorities []GroupPriority
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// GroupPriority selects one configurable source group by its exact, immutable code.
// The calculator considers only selected groups, in ascending Priority order;
// ties keep their configured slice order. No valid quote means trying the next
// group, including when all of the current group's sources report market closure.
// An empty list selects no groups, never an implicit list of every group.
type GroupPriority struct {
	GroupCode string
	Priority  int32
}

// Aggregation selects how eligible source prices are combined, following Auryx.
// GroupPriorities determines group fallback order, not this aggregation method.
type Aggregation string

const (
	AggregationMedian        Aggregation = "median"
	AggregationMean          Aggregation = "mean"
	AggregationMin           Aggregation = "min"
	AggregationMax           Aggregation = "max"
	AggregationFirstQuartile Aggregation = "first_quartile"
	AggregationThirdQuartile Aggregation = "third_quartile"
)
