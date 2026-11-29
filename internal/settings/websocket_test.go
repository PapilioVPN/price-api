package settings_test

import (
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/settings"
)

func TestWebSocketBoundsAreRequiredOnlyWhenEnabled(t *testing.T) {
	if err := (settings.WebSocketConfig{}).Validate(); err != nil {
		t.Fatal(err)
	}
	valid := settings.WebSocketConfig{Enabled: true, Channel: "prices", MaxConnections: 100, MaxMessageBytes: 1024, WriteTimeout: time.Second}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*settings.WebSocketConfig){
		func(c *settings.WebSocketConfig) { c.Channel = "" },
		func(c *settings.WebSocketConfig) { c.MaxConnections = 0 },
		func(c *settings.WebSocketConfig) { c.MaxMessageBytes = -1 },
		func(c *settings.WebSocketConfig) { c.WriteTimeout = 0 },
		func(c *settings.WebSocketConfig) { c.OriginPatterns = []string{"*"} },
	} {
		cfg := valid
		change(&cfg)
		if err := cfg.Validate(); err == nil {
			t.Fatal("invalid enabled websocket accepted")
		}
	}
}
