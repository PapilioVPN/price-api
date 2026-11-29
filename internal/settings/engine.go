package settings

import (
	"errors"
	"math"
	"time"
)

type EngineConfig struct {
	ConfigurationCacheTTL time.Duration `koanf:"configuration_cache_ttl"`
	Queue                 string        `koanf:"queue"`
	Timeout               time.Duration `koanf:"timeout"`
	MaxRetry              int           `koanf:"max_retry"`
	Retention             time.Duration `koanf:"retention"`
	MaxResponseBytes      int64         `koanf:"max_response_bytes"`
}

func (c EngineConfig) Validate(jobs JobsConfig) error {
	if c.ConfigurationCacheTTL < time.Millisecond || c.ConfigurationCacheTTL%time.Millisecond != 0 ||
		jobs.Queues[c.Queue] <= 0 || c.Timeout < time.Second || c.Timeout%time.Second != 0 ||
		c.MaxRetry < 0 || c.Retention < time.Second || c.Retention%time.Second != 0 ||
		c.MaxResponseBytes <= 0 || c.MaxResponseBytes == math.MaxInt64 {
		return errors.New("engine requires a worker queue, positive whole-millisecond configuration_cache_ttl, whole-second timeout and retention, positive response bound, and nonnegative max_retry")
	}
	return nil
}
