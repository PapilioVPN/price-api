package settings

import (
	"errors"
	"net/url"
	"strings"
	"time"
)

// BridgeConfig enables final asset-price delivery to an existing JetStream stream.
type BridgeConfig struct {
	Enabled        bool          `koanf:"enabled"`
	URL            string        `koanf:"url"`
	Subject        string        `koanf:"subject"`
	Stream         string        `koanf:"stream"`
	ConnectTimeout time.Duration `koanf:"connect_timeout"`
}

func (c BridgeConfig) Validate() error {
	if !c.Enabled {
		return nil
	}
	u, err := url.Parse(c.URL)
	if err != nil || u.Host == "" || (u.Scheme != "nats" && u.Scheme != "tls") ||
		c.Subject == "" || strings.ContainsAny(c.Subject, " *>\t\r\n") ||
		strings.HasPrefix(c.Subject, ".") || strings.HasSuffix(c.Subject, ".") || strings.Contains(c.Subject, "..") ||
		c.Stream == "" || strings.ContainsAny(c.Stream, " .*>/\\\t\r\n") || c.ConnectTimeout <= 0 {
		return errors.New("bridge requires a NATS URL, concrete subject, stream name and positive connect_timeout")
	}
	return nil
}
