package settings

import (
	"errors"
	"strings"
	"time"
)

type JobsConfig struct {
	RedisURL          string         `koanf:"redis_url"`
	Concurrency       int            `koanf:"concurrency"`
	Queues            map[string]int `koanf:"queues"`
	ShutdownTimeout   time.Duration  `koanf:"shutdown_timeout"`
	TaskCheckInterval time.Duration  `koanf:"task_check_interval"`
}

func (c JobsConfig) Validate(http HTTPConfig) error {
	if c.RedisURL == "" {
		return errors.New("jobs redis_url is required")
	}
	if c.Concurrency <= 0 || len(c.Queues) == 0 || c.TaskCheckInterval <= 0 ||
		c.ShutdownTimeout <= 0 || c.ShutdownTimeout >= http.ShutdownTimeout {
		return errors.New("jobs requires positive concurrency, queues, polling and a shutdown_timeout shorter than http shutdown_timeout")
	}
	for name, priority := range c.Queues {
		if strings.TrimSpace(name) == "" || priority <= 0 {
			return errors.New("jobs queue names and positive priorities are required")
		}
	}
	return nil
}
