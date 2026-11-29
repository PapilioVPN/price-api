package domain

// HourSeconds is the intermediate storage resolution. Calendar-month candles
// store their actual duration, including February and leap years.
const HourSeconds int64 = 3600

// Compaction moves at most Limit source rows into coarser candles atomically.
// TargetSeconds zero selects calendar months in UTC rather than a fixed duration.
type Compaction struct {
	SourceSeconds int64
	TargetSeconds int64
	Before        int64
	Limit         int64
}

type CompactionResult struct {
	Rows    int64 `json:"rows"`
	Candles int64 `json:"candles"`
}
