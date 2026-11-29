package domain

import symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"

// Metadata describes the full requested [From, To) range, not just a page of
// returned points. Times use Unix milliseconds; IntervalSeconds identifies the
// actual returned fixed resolution. Calendar charts use IntervalMonths=1 and
// IntervalSeconds=0; their candles retain actual month durations. Currency is
// current symbol metadata or the latest successful asset price currency; it is
// empty when unavailable. Historical
// currency changes are not reconstructed from today's configuration.
// Optional values remain nil when their underlying observations are absent.
// PreviousClose is the last close before From. ReferencePrice uses it when
// available, otherwise the range's Open. Change is Close minus ReferencePrice;
// ChangeBPS expresses that change in basis points (125 means 1.25 percent) and
// remains nil for a zero or absent reference. Change/ChangeBPS also remain nil
// when their exact derived result cannot fit int64; ChangeBPS rounds to nearest
// basis point, choosing the even integer at a tie.
type Metadata struct {
	Type               string
	From               int64
	To                 int64
	IntervalSeconds    int64
	IntervalMonths     int64
	Currency           symboldomain.Currency
	PointCount         int64
	FirstSampleAt      *int64
	LastSampleAt       *int64
	Open               *int64
	High               *int64
	Low                *int64
	Close              *int64
	PreviousClose      *int64
	ReferencePrice     *int64
	Change             *int64
	ChangeBPS          *int64
	IsLastCandleClosed *bool
}
