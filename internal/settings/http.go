package settings

import (
	"errors"
	"strings"
	"time"
)

type HTTPConfig struct {
	Address         string        `koanf:"address"`
	ReadTimeout     time.Duration `koanf:"read_timeout"`
	WriteTimeout    time.Duration `koanf:"write_timeout"`
	IdleTimeout     time.Duration `koanf:"idle_timeout"`
	ShutdownTimeout time.Duration `koanf:"shutdown_timeout"`
	RequestTimeout  time.Duration `koanf:"request_timeout"`
	MaxBodyBytes    int64         `koanf:"max_body_bytes"`
	DefaultLimit    int           `koanf:"default_limit"`
	MaxLimit        int           `koanf:"max_limit"`
	MaxBatchSize    int           `koanf:"max_batch_size"`
}

func (c HTTPConfig) Validate() error {
	if strings.TrimSpace(c.Address) == "" || c.ReadTimeout <= 0 || c.WriteTimeout <= 0 ||
		c.IdleTimeout <= 0 || c.ShutdownTimeout <= 0 {
		return errors.New("http address and positive timeouts are required")
	}
	if c.RequestTimeout <= 0 || c.RequestTimeout >= c.WriteTimeout ||
		c.MaxBodyBytes <= 0 || c.DefaultLimit <= 0 || c.MaxLimit < c.DefaultLimit || c.MaxBatchSize <= 0 {
		return errors.New("http request_timeout must be positive and shorter than write_timeout; positive body, page and batch limits are required")
	}
	return nil
}
