package settings

import (
	"errors"
	"strings"
)

type AuthConfig struct {
	Algorithm    string `koanf:"algorithm"`
	Key          string `koanf:"key"`
	PricingScope string `koanf:"pricing_scope"`
}

func (c AuthConfig) Validate() error {
	if c.Algorithm != "HS256" || c.Key == "" {
		return errors.New("auth requires HS256 and the Core signing key")
	}
	if strings.TrimSpace(c.PricingScope) == "" {
		return errors.New("auth pricing_scope is required")
	}
	return nil
}
