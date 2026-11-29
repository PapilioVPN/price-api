package settings

import (
	"errors"
	"time"
)

type CalculatorConfig struct {
	ConfigurationCacheTTL time.Duration `koanf:"configuration_cache_ttl"`
	Queue                 string        `koanf:"queue"`
	Timeout               time.Duration `koanf:"timeout"`
	MaxRetry              int           `koanf:"max_retry"`
	Retention             time.Duration `koanf:"retention"`
}

func (c CalculatorConfig) Validate(jobs JobsConfig) error {
	if c.ConfigurationCacheTTL < time.Millisecond || c.ConfigurationCacheTTL%time.Millisecond != 0 ||
		jobs.Queues[c.Queue] <= 0 || c.Timeout < time.Second || c.Timeout%time.Second != 0 ||
		c.MaxRetry < 0 || c.Retention < time.Second || c.Retention%time.Second != 0 {
		return errors.New("calculator requires a worker queue, positive whole-millisecond configuration_cache_ttl, whole-second timeout and retention, and nonnegative max_retry")
	}
	return nil
}
