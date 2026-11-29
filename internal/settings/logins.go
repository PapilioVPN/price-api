package settings

import (
	"errors"
	"math"
	"time"
)

type LoginConfig struct {
	Queue            string        `koanf:"queue"`
	Timeout          time.Duration `koanf:"timeout"`
	MaxRetry         int           `koanf:"max_retry"`
	Retention        time.Duration `koanf:"retention"`
	MaxResponseBytes int64         `koanf:"max_response_bytes"`
}

func (c LoginConfig) Validate(jobs JobsConfig) error {
	// Asynq persists these two options in whole seconds.
	if jobs.Queues[c.Queue] <= 0 || c.Timeout < time.Second || c.Timeout%time.Second != 0 ||
		c.MaxRetry < 0 || c.Retention < time.Second || c.Retention%time.Second != 0 ||
		c.MaxResponseBytes <= 0 || c.MaxResponseBytes == math.MaxInt64 {
		return errors.New("logins requires a worker queue, positive whole-second timeout and retention, positive response bound, and nonnegative max_retry")
	}
	return nil
}
