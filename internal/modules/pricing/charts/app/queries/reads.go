// Package queries owns bounded historical chart reads; it never executes pricing.
package queries

import (
	"context"
	"time"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/calculation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
)

type Store interface {
	GetAssetCode(context.Context, int64) (*string, error)
	GetAssetIDByCode(context.Context, string, *bool, *bool) (*int64, error)
	GetSourceCurrency(context.Context, int64, int64) (*symboldomain.Currency, error)
	GetAssetChartCandles(context.Context, int64, int64, domain.Range) ([]domain.Candle, error)
	GetSourceChartCandles(context.Context, int64, int64, int64, domain.Range) ([]domain.Candle, error)
	GetAssetMonthlyCandles(context.Context, int64, int64, domain.Range) ([]domain.Candle, error)
	GetSourceMonthlyCandles(context.Context, int64, int64, int64, domain.Range) ([]domain.Candle, error)
	GetAssetPreviousClose(context.Context, int64, int64, int64) (*int64, error)
	GetSourcePreviousClose(context.Context, int64, int64, int64, int64) (*int64, error)
}

type Prices interface {
	GetPriceSnapshot(context.Context, string) (*pricedomain.PriceSnapshot, error)
}

type Pending interface {
	GetAssetPending(context.Context, int64, domain.Range) ([]domain.Observation, error)
	GetSourcePending(context.Context, int64, int64, domain.Range) ([]domain.Observation, error)
}

// Period describes one configured chart type, shared by line and candle reads.
type Period struct {
	Span     time.Duration
	Interval time.Duration
	Months   int
}

type Reads struct {
	Store          Store
	Prices         Prices
	Pending        Pending
	BaseInterval   time.Duration
	MaxReadCandles int64
	Periods        map[string]Period
}

// window derives the rolling period from the server clock. Its first bucket is
// aligned so all returned points belong to the reported range; To remains now.
func (q Reads) window(kind string, now time.Time) (domain.Range, error) {
	period, ok := q.Periods[kind]
	if !ok {
		return domain.Range{}, &domain.ValidationError{Field: "type"}
	}
	if period.Months > 0 {
		// Include the requested complete months and the current partial month,
		// consistent with fixed periods including their current partial bucket.
		now = now.UTC()
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -period.Months, 0)
		input := domain.Range{From: start.UnixMilli(), To: now.UnixMilli(), IntervalMonths: 1}
		if input.From < 0 || input.To <= input.From || int64(period.Months) >= q.MaxReadCandles {
			return domain.Range{}, &domain.ValidationError{Field: "type"}
		}
		return input, nil
	}
	width := period.Interval.Milliseconds()
	input := domain.Range{From: now.Add(-period.Span).UnixMilli() / width * width,
		To: now.UnixMilli(), IntervalSeconds: int64(period.Interval / time.Second)}
	base := q.BaseInterval.Milliseconds()
	count := (input.To - input.From) / base
	if (input.To-input.From)%base != 0 {
		count++
	}
	if input.From < 0 || input.To <= input.From || count > q.MaxReadCandles {
		return domain.Range{}, &domain.ValidationError{Field: "type"}
	}
	return input, nil
}

func (q Reads) Asset(ctx context.Context, id int64, kind string, now time.Time) (domain.Chart, error) {
	if id <= 0 {
		return domain.Chart{}, &domain.ValidationError{Field: "asset_id"}
	}
	input, err := q.window(kind, now)
	if err != nil {
		return domain.Chart{}, err
	}
	code, err := q.Store.GetAssetCode(ctx, id)
	if err != nil {
		return domain.Chart{}, err
	}
	if code == nil {
		return domain.Chart{}, domain.ErrNotFound
	}
	return q.asset(ctx, id, *code, kind, input, now)
}

// asset materializes one resolved asset series, including pending cached samples.
func (q Reads) asset(ctx context.Context, id int64, code, kind string, input domain.Range, now time.Time) (domain.Chart, error) {
	// Snapshot pending samples before SQL: anything acknowledged during this read
	// has already been persisted and will also be visible to the following query.
	pending, err := q.Pending.GetAssetPending(ctx, id, input)
	if err != nil {
		return domain.Chart{}, err
	}
	var values []domain.Candle
	if input.IntervalMonths == 1 {
		values, err = q.Store.GetAssetMonthlyCandles(ctx, id, int64(q.BaseInterval/time.Second), input)
	} else {
		values, err = q.Store.GetAssetChartCandles(ctx, id, int64(q.BaseInterval/time.Second), input)
	}
	if err != nil {
		return domain.Chart{}, err
	}
	previous, err := q.Store.GetAssetPreviousClose(ctx, id, int64(q.BaseInterval/time.Second), input.From)
	if err != nil {
		return domain.Chart{}, err
	}
	value := calculation.Chart(calculation.WithPending(values, pending, input), previous, input, now.UnixMilli())
	value.Metadata.Type = kind
	price, err := q.Prices.GetPriceSnapshot(ctx, code)
	if err != nil {
		return domain.Chart{}, err
	}
	if price != nil {
		value.Metadata.Currency = price.Currency
	}
	return value, nil
}

func (q Reads) Source(ctx context.Context, providerID, symbolID int64, kind string, now time.Time) (domain.Chart, error) {
	if providerID <= 0 {
		return domain.Chart{}, &domain.ValidationError{Field: "provider_id"}
	}
	if symbolID <= 0 {
		return domain.Chart{}, &domain.ValidationError{Field: "symbol_id"}
	}
	input, err := q.window(kind, now)
	if err != nil {
		return domain.Chart{}, err
	}
	currency, err := q.Store.GetSourceCurrency(ctx, providerID, symbolID)
	if err != nil {
		return domain.Chart{}, err
	}
	if currency == nil {
		return domain.Chart{}, domain.ErrNotFound
	}
	pending, err := q.Pending.GetSourcePending(ctx, providerID, symbolID, input)
	if err != nil {
		return domain.Chart{}, err
	}
	var values []domain.Candle
	if input.IntervalMonths == 1 {
		values, err = q.Store.GetSourceMonthlyCandles(ctx, providerID, symbolID, int64(q.BaseInterval/time.Second), input)
	} else {
		values, err = q.Store.GetSourceChartCandles(ctx, providerID, symbolID, int64(q.BaseInterval/time.Second), input)
	}
	if err != nil {
		return domain.Chart{}, err
	}
	previous, err := q.Store.GetSourcePreviousClose(ctx, providerID, symbolID, int64(q.BaseInterval/time.Second), input.From)
	if err != nil {
		return domain.Chart{}, err
	}
	value := calculation.Chart(calculation.WithPending(values, pending, input), previous, input, now.UnixMilli())
	value.Metadata.Type = kind
	value.Metadata.Currency = *currency
	return value, nil
}
