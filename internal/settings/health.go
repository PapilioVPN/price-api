package settings

import (
	"errors"
	"time"
)

type HealthConfig struct {
	Timeout      time.Duration `koanf:"timeout"`
	URL          string        `koanf:"url"`
	CheckTimeout time.Duration `koanf:"check_timeout"`
}

func (c HealthConfig) Validate(http HTTPConfig) error {
	if c.Timeout <= 0 || c.Timeout >= http.WriteTimeout {
		return errors.New("health timeout must be positive and shorter than http write_timeout")
	}
	if c.CheckTimeout <= 0 || c.URL == "" {
		return errors.New("health check URL and positive check_timeout are required")
	}
	return nil
}
