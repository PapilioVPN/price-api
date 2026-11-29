package domain

import "time"

// Configuration supplies every mutable global setting without persistence metadata.
type Configuration struct {
	EngineEnabled        bool
	EngineInterval       time.Duration
	MaxConcurrentFetches int
}

// AssetConfiguration replaces the complete per-asset pricing configuration.
// Group codes are exact; nil/empty GroupPriorities clears the group selection.
type AssetConfiguration struct {
	IsActive        bool
	Interval        time.Duration
	Aggregation     Aggregation
	GroupPriorities []GroupPriority
}
