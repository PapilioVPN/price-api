// Package settings loads typed application configuration exclusively from YAML.
package settings

import (
	"errors"

	"github.com/go-viper/mapstructure/v2"
	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
)

type Config struct {
	WebSocket  WebSocketConfig  `koanf:"websocket"`
	Bridge     BridgeConfig     `koanf:"bridge"`
	HTTP       HTTPConfig       `koanf:"http"`
	Postgres   PostgresConfig   `koanf:"postgres"`
	Redis      RedisConfig      `koanf:"redis"`
	Jobs       JobsConfig       `koanf:"jobs"`
	Logins     LoginConfig      `koanf:"logins"`
	Engine     EngineConfig     `koanf:"engine"`
	Calculator CalculatorConfig `koanf:"calculator"`
	Charts     ChartsConfig     `koanf:"charts"`
	Bubbles    BubblesConfig    `koanf:"bubbles"`
	Auth       AuthConfig       `koanf:"auth"`
	Health     HealthConfig     `koanf:"health"`
}

// Load reads application settings exclusively from the selected YAML file.
func Load(path string) (Config, error) {
	k := koanf.New(".")
	if err := k.Load(file.Provider(path), yaml.Parser()); err != nil {
		return Config{}, errors.New("cannot read configuration YAML")
	}
	var cfg Config
	if err := k.UnmarshalWithConf("", &cfg, koanf.UnmarshalConf{DecoderConfig: &mapstructure.DecoderConfig{
		ErrorUnused: true, WeaklyTypedInput: true, DecodeHook: mapstructure.StringToTimeDurationHookFunc(),
	}}); err != nil {
		// Decoder errors can contain configuration values, including credentials.
		return Config{}, errors.New("invalid configuration types")
	}
	return cfg, cfg.Validate()
}

// Validate delegates to each section, passing only its actual cross-section dependencies.
func (c Config) Validate() error {
	for _, err := range []error{
		c.HTTP.Validate(), c.Postgres.Validate(), c.Redis.Validate(), c.Bridge.Validate(), c.WebSocket.Validate(),
		c.Jobs.Validate(c.HTTP), c.Logins.Validate(c.Jobs),
		c.Auth.Validate(), c.Engine.Validate(c.Jobs), c.Calculator.Validate(c.Jobs),
		c.Bubbles.Validate(c.Jobs), c.Charts.Validate(c.Jobs), c.Health.Validate(c.HTTP),
	} {
		if err != nil {
			return err
		}
	}
	return nil
}
