// Package domain defines numeric price candles and chart results without I/O.
package domain

// Candle summarizes valid price observations in one half-open time bucket.
// Timestamp is the bucket start in Unix milliseconds (UTC); IntervalSeconds is
// its duration in whole seconds. FirstSampleAt and LastSampleAt are the actual
// observation times in Unix milliseconds, not the times a worker handled them.
// Amounts use the series currency's smallest unit, without floating point.
type Candle struct {
	Timestamp       int64
	IntervalSeconds int64
	Open            int64
	High            int64
	Low             int64
	Close           int64
	FirstSampleAt   int64
	LastSampleAt    int64
}

// AssetCandle belongs to a final asset price, including a derived asset.
type AssetCandle struct {
	AssetID int64
	Candle
}

// SourceCandle belongs to one provider's price for one symbol. Fetchers and
// extractors do not create separate chart series for that same pair.
type SourceCandle struct {
	ProviderID int64
	SymbolID   int64
	Candle
}

// LinePoint projects a candle's Timestamp and Close without separate storage.
type LinePoint struct {
	Timestamp int64
	Value     int64
}
