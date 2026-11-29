package domain

// Range is an internally derived chart window in Unix milliseconds.
// It is not a public request contract. From is aligned to the selected resolution;
// To is the server time. Fixed intervals use IntervalSeconds; calendar-month
// output uses IntervalMonths=1 and IntervalSeconds=0.
type Range struct {
	From, To        int64
	IntervalSeconds int64
	IntervalMonths  int64
}

type Chart struct {
	Candles  []Candle
	Metadata Metadata
}

type ValidationError struct{ Field string }

func (e *ValidationError) Error() string { return "invalid chart field: " + e.Field }
