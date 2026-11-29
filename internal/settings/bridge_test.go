package settings_test

import (
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/settings"
)

func TestBridgeOnlyRequiresConnectionSettingsWhenEnabled(t *testing.T) {
	if err := (settings.BridgeConfig{}).Validate(); err != nil {
		t.Fatal(err)
	}
	valid := settings.BridgeConfig{Enabled: true, URL: "tls://nats.example:4222", Subject: "pricing.assets.prices.v1", Stream: "PRICING", ConnectTimeout: time.Second}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*settings.BridgeConfig){
		func(c *settings.BridgeConfig) { c.URL = "https://nats.example" },
		func(c *settings.BridgeConfig) { c.URL = "nats://" },
		func(c *settings.BridgeConfig) { c.Subject = "prices.*" },
		func(c *settings.BridgeConfig) { c.Subject = "prices..v1" },
		func(c *settings.BridgeConfig) { c.Stream = "" },
		func(c *settings.BridgeConfig) { c.ConnectTimeout = 0 },
	} {
		cfg := valid
		change(&cfg)
		if err := cfg.Validate(); err == nil {
			t.Fatal("invalid enabled bridge accepted")
		}
	}
}
