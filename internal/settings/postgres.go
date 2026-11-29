package settings

import (
	"errors"
	"time"
)

type PostgresConfig struct {
	URL              string        `koanf:"url"`
	MaxConnections   int32         `koanf:"max_connections"`
	MigrationTimeout time.Duration `koanf:"migration_timeout"`
}

func (c PostgresConfig) Validate() error {
	if c.URL == "" || c.MaxConnections <= 0 {
		return errors.New("postgres URL and positive max_connections are required")
	}
	if c.MigrationTimeout <= 0 {
		return errors.New("postgres migration_timeout must be positive")
	}
	return nil
}
