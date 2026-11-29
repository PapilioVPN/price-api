package history

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type Metadata struct {
	Type string `json:"type"`
	From int64  `json:"from"`
	To   int64  `json:"to"`
	// A calendar month has no fixed second duration, so this is null for archives.
	IntervalSeconds *int64 `json:"interval_seconds"`
	IntervalMonths  int64  `json:"interval_months,omitempty"`
	// Currency is current series metadata, not a historical FX conversion.
	// Asset currency is absent when no final successful cached price exists.
	Currency           *symboldomain.Currency `json:"currency"`
	PointCount         int64                  `json:"point_count"`
	FirstSampleAt      *int64                 `json:"first_sample_at"`
	LastSampleAt       *int64                 `json:"last_sample_at"`
	Open               *int64                 `json:"open"`
	High               *int64                 `json:"high"`
	Low                *int64                 `json:"low"`
	Close              *int64                 `json:"close"`
	PreviousClose      *int64                 `json:"previous_close"`
	ReferencePrice     *int64                 `json:"reference_price"`
	Change             *int64                 `json:"change"`
	ChangeBPS          *int64                 `json:"change_bps"`
	IsLastCandleClosed *bool                  `json:"is_last_candle_closed"`
}

type Candle struct {
	Timestamp     int64 `json:"timestamp"`
	Open          int64 `json:"open"`
	High          int64 `json:"high"`
	Low           int64 `json:"low"`
	Close         int64 `json:"close"`
	FirstSampleAt int64 `json:"first_sample_at"`
	LastSampleAt  int64 `json:"last_sample_at"`
	IsClosed      bool  `json:"is_closed"`
}

type LinePoint struct {
	Timestamp int64 `json:"timestamp"`
	Value     int64 `json:"value"`
}

type Candles = httpresponse.Response[[]Candle, Metadata]
type Line = httpresponse.Response[[]LinePoint, Metadata]

func metadata(v domain.Metadata) Metadata {
	result := Metadata{Type: v.Type, From: v.From, To: v.To, IntervalMonths: v.IntervalMonths, PointCount: v.PointCount,
		FirstSampleAt: v.FirstSampleAt, LastSampleAt: v.LastSampleAt, Open: v.Open, High: v.High, Low: v.Low, Close: v.Close,
		PreviousClose: v.PreviousClose, ReferencePrice: v.ReferencePrice, Change: v.Change, ChangeBPS: v.ChangeBPS, IsLastCandleClosed: v.IsLastCandleClosed}
	if v.IntervalMonths == 0 {
		result.IntervalSeconds = &v.IntervalSeconds
	}
	if v.Currency != "" {
		result.Currency = &v.Currency
	}
	return result
}
func candlePoints(value domain.Chart, now int64) []Candle {
	result := make([]Candle, 0, len(value.Candles))
	for _, v := range value.Candles {
		result = append(result, Candle{Timestamp: v.Timestamp, Open: v.Open, High: v.High, Low: v.Low, Close: v.Close,
			FirstSampleAt: v.FirstSampleAt, LastSampleAt: v.LastSampleAt, IsClosed: v.Timestamp <= now && v.IntervalSeconds*1000 <= now-v.Timestamp})
	}
	return result
}
func linePoints(value domain.Chart) []LinePoint {
	result := make([]LinePoint, 0, len(value.Candles))
	for _, v := range value.Candles {
		result = append(result, LinePoint{Timestamp: v.Timestamp, Value: v.Close})
	}
	return result
}
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(r.Context().Err(), context.Canceled) {
		return
	}
	var invalid *domain.ValidationError
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(r.Context().Err(), context.DeadlineExceeded):
		httpresponse.Error(w, http.StatusGatewayTimeout, httpresponse.RequestTimeout, "Request timed out")
	case errors.As(err, &invalid):
		httpresponse.Invalid(w, invalid.Field, "Invalid chart field: "+invalid.Field)
	case errors.Is(err, domain.ErrNotFound):
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Chart series owner not found")
	default:
		slog.ErrorContext(r.Context(), "chart history read failed")
		httpresponse.Error(w, http.StatusInternalServerError, httpresponse.ServerError, "Internal server error")
	}
}
