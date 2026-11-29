package calculation

import (
	"math/big"
	"sort"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	"github.com/PapilioVPN/price-api/internal/shared/integer"
)

// WithPending combines persisted buckets and pending observations. OHLC merging
// is idempotent when a sample is both committed and awaiting acknowledgement.
// Inputs stay immutable; Chart performs the final rollup and metadata calculation.
func WithPending(values []domain.Candle, pending []domain.Observation, input domain.Range) []domain.Candle {
	result := make([]domain.Candle, 0, len(values)+len(pending))
	result = append(result, values...)
	for _, sample := range pending {
		result = append(result, bucket(observation(sample), input))
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].Timestamp < result[j].Timestamp })
	return result
}

// Chart rolls ascending base candles into UTC buckets without filling gaps or
// inventing observations. Metadata describes every returned bucket in the range.
func Chart(values []domain.Candle, previous *int64, input domain.Range, now int64) domain.Chart {
	result := domain.Chart{Candles: make([]domain.Candle, 0), Metadata: domain.Metadata{
		From: input.From, To: input.To, IntervalSeconds: input.IntervalSeconds, IntervalMonths: input.IntervalMonths, PreviousClose: previous, ReferencePrice: previous}}
	for _, value := range values {
		value = bucket(value, input)
		n := len(result.Candles)
		if n > 0 && result.Candles[n-1].Timestamp == value.Timestamp {
			result.Candles[n-1] = Merge(result.Candles[n-1], value)
		} else {
			result.Candles = append(result.Candles, value)
		}
	}
	m := &result.Metadata
	m.PointCount = int64(len(result.Candles))
	if len(result.Candles) == 0 {
		return result
	}
	first, last := result.Candles[0], result.Candles[len(result.Candles)-1]
	high, low := first.High, first.Low
	for _, value := range result.Candles[1:] {
		if value.High > high {
			high = value.High
		}
		if value.Low < low {
			low = value.Low
		}
	}
	m.Open, m.High, m.Low, m.Close = &first.Open, &high, &low, &last.Close
	m.FirstSampleAt, m.LastSampleAt = &first.FirstSampleAt, &last.LastSampleAt
	closed := last.Timestamp <= now && last.IntervalSeconds*1000 <= now-last.Timestamp
	m.IsLastCandleClosed = &closed
	m.ReferencePrice = previous
	if previous == nil {
		m.ReferencePrice = m.Open
	}
	change := new(big.Int).Sub(big.NewInt(last.Close), big.NewInt(*m.ReferencePrice))
	// Derived metadata stays absent if it cannot be represented by the int64 wire contract.
	if change.IsInt64() {
		n := change.Int64()
		m.Change = &n
	}
	if *m.ReferencePrice != 0 {
		ratio := new(big.Rat).SetFrac(new(big.Int).Mul(change, big.NewInt(10000)), big.NewInt(*m.ReferencePrice))
		bps := integer.Round(ratio)
		if bps.IsInt64() {
			n := bps.Int64()
			m.ChangeBPS = &n
		}
	}
	return result
}
