package settings

import (
	"errors"
	"time"
)

type BubblesConfig struct {
	Queue     string        `koanf:"queue"`
	Timeout   time.Duration `koanf:"timeout"`
	MaxRetry  int           `koanf:"max_retry"`
	Retention time.Duration `koanf:"retention"`
}

func (c BubblesConfig) Validate(jobs JobsConfig) error {
	if jobs.Queues[c.Queue] <= 0 || c.Timeout < time.Second || c.Timeout%time.Second != 0 ||
		c.MaxRetry < 0 || c.Retention < time.Second || c.Retention%time.Second != 0 {
		return errors.New("bubbles requires a worker queue, positive whole-second timeout and retention, and nonnegative max_retry")
	}
	return nil
}
