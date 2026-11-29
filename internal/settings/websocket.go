package settings

import (
	"errors"
	"strings"
	"time"
)

type WebSocketConfig struct {
	Channel         string        `koanf:"channel"`
	Enabled         bool          `koanf:"enabled"`
	OriginPatterns  []string      `koanf:"origin_patterns"`
	MaxConnections  int64         `koanf:"max_connections"`
	MaxMessageBytes int64         `koanf:"max_message_bytes"`
	WriteTimeout    time.Duration `koanf:"write_timeout"`
}

func (c WebSocketConfig) Validate() error {
	if c.Enabled && (strings.TrimSpace(c.Channel) == "" || c.MaxConnections <= 0 || c.MaxMessageBytes <= 0 || c.WriteTimeout <= 0) {
		return errors.New("websocket requires a channel and positive max_connections, max_message_bytes and write_timeout")
	}
	for _, origin := range c.OriginPatterns {
		if origin == "" || origin == "*" {
			return errors.New("websocket origin_patterns must identify permitted hosts")
		}
	}
	return nil
}
