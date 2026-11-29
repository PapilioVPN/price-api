package settings

import (
	"errors"
)

type RedisConfig struct {
	URL string `koanf:"url"`
}

func (c RedisConfig) Validate() error {
	if c.URL == "" {
		return errors.New("redis URL is required")
	}
	return nil
}
