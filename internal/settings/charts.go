package settings

import (
	"errors"
	"math"
	"strings"
	"time"
)

type ChartPeriodConfig struct {
	Span     time.Duration `koanf:"span"`
	Interval time.Duration `koanf:"interval"`
	Months   int           `koanf:"months"`
}

type ChartHistoryConfig struct {
	MinuteKeep         time.Duration `koanf:"minute_keep"`
	HourKeep           time.Duration `koanf:"hour_keep"`
	CompactionInterval time.Duration `koanf:"compaction_interval"`
}

type ChartsConfig struct {
	History        ChartHistoryConfig           `koanf:"history"`
	Periods        map[string]ChartPeriodConfig `koanf:"periods"`
	MaxReadCandles int64                        `koanf:"max_read_candles"`
	BatchSize      int64                        `koanf:"batch_size"`
	Interval       time.Duration                `koanf:"interval"`
	FlushInterval  time.Duration                `koanf:"flush_interval"`
	Queue          string                       `koanf:"queue"`
	Timeout        time.Duration                `koanf:"timeout"`
	Retention      time.Duration                `koanf:"retention"`
	MaxRetry       int                          `koanf:"max_retry"`
}

func (c ChartsConfig) Validate(jobs JobsConfig) error {
	if c.MaxReadCandles <= 0 || c.BatchSize <= 0 || c.Interval < time.Second || c.Interval%time.Second != 0 ||
		c.FlushInterval < time.Second || c.FlushInterval%time.Second != 0 ||
		jobs.Queues[c.Queue] <= 0 || c.Timeout < time.Second || c.Timeout%time.Second != 0 ||
		c.Retention < time.Second || c.Retention%time.Second != 0 || c.MaxRetry < 0 ||
		c.Timeout > time.Duration(math.MaxInt64)-c.FlushInterval {
		return errors.New("charts requires positive batch_size and max_read_candles, a worker queue, positive whole-second interval, flush_interval, timeout and retention, and nonnegative max_retry")
	}

	if len(c.Periods) == 0 {
		return errors.New("charts periods are required")
	}
	history := c.History
	if history.MinuteKeep < time.Hour || history.MinuteKeep%time.Hour != 0 ||
		history.HourKeep <= history.MinuteKeep || history.HourKeep%time.Hour != 0 ||
		history.CompactionInterval < time.Second || history.CompactionInterval%time.Second != 0 ||
		c.Interval >= time.Hour || time.Hour%c.Interval != 0 ||
		c.Timeout > time.Duration(math.MaxInt64)-history.CompactionInterval {
		return errors.New("chart history requires increasing whole-hour minute_keep/hour_keep, a positive whole-second compaction_interval and a base interval dividing one hour")
	}
	for name, period := range c.Periods {
		if period.Months != 0 {
			// Calendar reads aggregate all stored resolutions in SQL and return
			// at most Months complete candles plus the current partial month.
			if strings.TrimSpace(name) == "" || strings.TrimSpace(name) != name || period.Months < 1 ||
				int64(period.Months) >= c.MaxReadCandles || period.Span != 0 || period.Interval != 0 {
				return errors.New("calendar chart periods require a nonempty name and positive months below max_read_candles, without span or interval")
			}
			continue
		}
		if strings.TrimSpace(name) == "" || strings.TrimSpace(name) != name || period.Span <= 0 || period.Interval <= 0 ||
			period.Interval%c.Interval != 0 || period.Span%period.Interval != 0 {
			return errors.New("chart periods require an exact nonempty name, positive span and interval, and aligned intervals")
		}
		if period.Span > history.HourKeep || period.Interval > 24*time.Hour ||
			24*time.Hour%period.Interval != 0 ||
			(period.Span >= history.MinuteKeep && period.Interval%time.Hour != 0) ||
			(period.Span < history.MinuteKeep && history.MinuteKeep-period.Span < period.Interval && period.Interval%time.Hour != 0) {
			return errors.New("chart periods must fit retained detail: fixed periods end within hour_keep, intervals divide a UTC day, and older periods use whole hours")
		}
		// The aligned start can extend the span by up to one output interval.
		readCandles := int64(period.Span/c.Interval + period.Interval/c.Interval)
		if readCandles > c.MaxReadCandles {
			return errors.New("chart period exceeds max_read_candles")
		}
	}

	return nil
}
