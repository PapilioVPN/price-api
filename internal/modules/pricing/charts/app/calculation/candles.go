// Package calculation computes integer OHLC values from materialized observations.
package calculation

import (
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
)

func FromObservation(value domain.Observation, intervalSeconds int64) domain.Candle {
	return bucket(observation(value), domain.Range{IntervalSeconds: intervalSeconds})
}

func observation(value domain.Observation) domain.Candle {
	return domain.Candle{Timestamp: value.Timestamp,
		Open: value.Price, High: value.Price, Low: value.Price, Close: value.Price,
		FirstSampleAt: value.Timestamp, LastSampleAt: value.Timestamp}
}

// bucket retains each calendar month's actual duration; a month is never
// approximated as thirty days. Prices and actual sample times remain untouched.
func bucket(value domain.Candle, input domain.Range) domain.Candle {
	if input.IntervalMonths == 1 {
		at := time.UnixMilli(value.Timestamp).UTC()
		start := time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, time.UTC)
		value.Timestamp = start.UnixMilli()
		value.IntervalSeconds = int64(start.AddDate(0, 1, 0).Sub(start) / time.Second)
	} else {
		width := input.IntervalSeconds * 1000
		value.Timestamp = value.Timestamp / width * width
		value.IntervalSeconds = input.IntervalSeconds
	}
	return value
}

// Merge combines candles of the same series and bucket, including late samples.
// Equal timestamps keep the first open and use the newly supplied close.
func Merge(previous, next domain.Candle) domain.Candle {
	if next.FirstSampleAt < previous.FirstSampleAt {
		previous.Open, previous.FirstSampleAt = next.Open, next.FirstSampleAt
	}
	if next.LastSampleAt >= previous.LastSampleAt {
		previous.Close, previous.LastSampleAt = next.Close, next.LastSampleAt
	}
	if next.High > previous.High {
		previous.High = next.High
	}
	if next.Low < previous.Low {
		previous.Low = next.Low
	}
	return previous
}
