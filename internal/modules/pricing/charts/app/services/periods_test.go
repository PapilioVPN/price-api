package services

import (
	"errors"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
)

func TestPeriodDerivesWindowFromServerTime(t *testing.T) {
	now := time.Date(2026, 11, 17, 10, 17, 43, 123000000, time.UTC)
	q := Reads{BaseInterval: time.Minute, MaxReadCandles: 600000, Periods: map[string]Period{
		"daily":       {Span: 24 * time.Hour, Interval: 5 * time.Minute},
		"weekly":      {Span: 7 * 24 * time.Hour, Interval: 30 * time.Minute},
		"monthly":     {Span: 30 * 24 * time.Hour, Interval: 2 * time.Hour},
		"six_monthly": {Span: 180 * 24 * time.Hour, Interval: 12 * time.Hour},
		"yearly":      {Span: 365 * 24 * time.Hour, Interval: 24 * time.Hour},
	}}
	for name, period := range q.Periods {
		got, err := q.window(name, now)
		if err != nil {
			t.Fatal(name, err)
		}
		since := now.Add(-period.Span).UnixMilli()
		width := period.Interval.Milliseconds()
		if got.To != now.UnixMilli() || got.From > since || since-got.From >= width || got.From%width != 0 || got.IntervalSeconds != int64(period.Interval/time.Second) {
			t.Fatal("wrong rolling window", name, got)
		}
	}
	// Configuration can change an existing type's resolution and define a new type.
	q.Periods["daily"] = Period{Span: 24 * time.Hour, Interval: 10 * time.Minute}
	got, err := q.window("daily", now)
	if err != nil || got.IntervalSeconds != 600 {
		t.Fatal("daily interval was hardcoded", got, err)
	}
	q.Periods["custom"] = Period{Span: time.Hour, Interval: time.Minute}
	if _, err := q.window("custom", now); err != nil {
		t.Fatal(err)
	}
	if _, err := q.window("not-configured", now); err == nil {
		t.Fatal("unknown type accepted")
	}
	q.MaxReadCandles = 100
	_, err = q.window("daily", now)
	var invalid *domain.ValidationError
	if !errors.As(err, &invalid) || invalid.Field != "type" {
		t.Fatal("read capacity ignored", err)
	}
}

func TestArchiveWindowUsesCompleteUTCCalendarMonthsAndBounds(t *testing.T) {
	// In UTC this is still February. Starting from the first of the month also
	// avoids AddDate's end-of-month normalization around leap years.
	now := time.Date(2025, 3, 1, 1, 0, 0, 0, time.FixedZone("test", 3*3600+1800))
	q := Reads{MaxReadCandles: 100, Periods: map[string]Period{"archive": {Months: 12}}}
	got, err := q.window("archive", now)
	if err != nil || got.From != time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC).UnixMilli() ||
		got.To != now.UnixMilli() || got.IntervalMonths != 1 || got.IntervalSeconds != 0 {
		t.Fatal("incorrect calendar window", got, err)
	}
	q.Periods["archive"] = Period{Months: 24}
	got, err = q.window("archive", now)
	if err != nil || got.From != time.Date(2023, 2, 1, 0, 0, 0, 0, time.UTC).UnixMilli() {
		t.Fatal("configured month count ignored", got, err)
	}
	q.MaxReadCandles = 24 // Twenty-four complete months plus the current one.
	if _, err := q.window("archive", now); err == nil {
		t.Fatal("calendar point bound ignored")
	}
	q.MaxReadCandles = 1000
	if _, err := q.window("archive", time.UnixMilli(1)); err == nil {
		t.Fatal("calendar window before Unix epoch accepted")
	}
}
