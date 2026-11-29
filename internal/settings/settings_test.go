package settings_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/settings"
)

func sample(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../config.example.yml")
	if err != nil {
		t.Fatal(err)
	}
	data = []byte(strings.Replace(string(data), "key: \"\"", "key: test-signing-key", 1))
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSettingsComeOnlyFromYAML(t *testing.T) {
	t.Setenv("PRICE_AUTH__KEY", "ambient-key-must-not-override-the-file")
	t.Setenv("PRICE_HTTP__READ_TIMEOUT", "7s")
	cfg, err := settings.Load(sample(t))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.ReadTimeout != 10*time.Second || cfg.Auth.Key != "test-signing-key" {
		t.Fatal("settings were not taken exclusively from YAML")
	}
}

func TestLoadRejectsMissingSecretAndUnknownSettings(t *testing.T) {
	if _, err := settings.Load("../../config.example.yml"); err == nil {
		t.Fatal("missing signing key must fail startup")
	}
	path := sample(t)
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = file.WriteString("unknown_setting: private-value\n")
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	_, err = settings.Load(path)
	if err == nil || strings.Contains(err.Error(), "private-value") {
		t.Fatalf("unknown settings must fail without exposing values: %v", err)
	}
}

func TestExecutionLimitsComeFromYAMLAndAreValidated(t *testing.T) {
	cfg, err := settings.Load(sample(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*settings.Config){
		func(c *settings.Config) { c.HTTP.RequestTimeout = c.HTTP.WriteTimeout },
		func(c *settings.Config) { c.HTTP.MaxBodyBytes = 0 },
		func(c *settings.Config) { c.HTTP.MaxLimit = c.HTTP.DefaultLimit - 1 },
		func(c *settings.Config) { c.HTTP.MaxBatchSize = 0 },
		func(c *settings.Config) { c.Auth.PricingScope = " " },
		func(c *settings.Config) { c.Postgres.MigrationTimeout = 0 },
		func(c *settings.Config) { c.Jobs.Concurrency = 0 },
		func(c *settings.Config) { c.Jobs.Queues = map[string]int{"sources": 0} },
		func(c *settings.Config) { c.Jobs.TaskCheckInterval = 0 },
		func(c *settings.Config) { c.Jobs.ShutdownTimeout = c.HTTP.ShutdownTimeout },
		func(c *settings.Config) { c.Logins.Queue = "unconsumed" },
		func(c *settings.Config) { c.Logins.Timeout = 500 * time.Millisecond },
		func(c *settings.Config) { c.Logins.Retention = 1500 * time.Millisecond },
		func(c *settings.Config) { c.Logins.MaxRetry = -1 },
		func(c *settings.Config) { c.Logins.MaxResponseBytes = 0 },
		func(c *settings.Config) { c.Engine.Queue = "unconsumed" },
		func(c *settings.Config) { c.Engine.ConfigurationCacheTTL = 0 },
		func(c *settings.Config) { c.Engine.ConfigurationCacheTTL = time.Microsecond },
		func(c *settings.Config) { c.Engine.Timeout = 500 * time.Millisecond },
		func(c *settings.Config) { c.Engine.Retention = 1500 * time.Millisecond },
		func(c *settings.Config) { c.Engine.MaxRetry = -1 },
		func(c *settings.Config) { c.Engine.MaxResponseBytes = 0 },
		func(c *settings.Config) { c.Calculator.ConfigurationCacheTTL = 0 },
		func(c *settings.Config) { c.Calculator.ConfigurationCacheTTL = time.Microsecond },
		func(c *settings.Config) { c.Calculator.Queue = "unconsumed" },
		func(c *settings.Config) { c.Calculator.Timeout = 500 * time.Millisecond },
		func(c *settings.Config) { c.Calculator.Timeout = 1500 * time.Millisecond },
		func(c *settings.Config) { c.Calculator.Retention = 1500 * time.Millisecond },
		func(c *settings.Config) { c.Calculator.MaxRetry = -1 },
		func(c *settings.Config) { c.Bubbles.Queue = "unconsumed" },
		func(c *settings.Config) { c.Bubbles.Timeout = 0 },
		func(c *settings.Config) { c.Bubbles.Timeout = 1500 * time.Millisecond },
		func(c *settings.Config) { c.Bubbles.Retention = 0 },
		func(c *settings.Config) { c.Bubbles.Retention = 1500 * time.Millisecond },
		func(c *settings.Config) { c.Bubbles.MaxRetry = -1 },
		func(c *settings.Config) { c.Charts.BatchSize = 0 },
		func(c *settings.Config) { c.Charts.MaxReadCandles = 0 },
		func(c *settings.Config) { c.Charts.Interval = 0 },
		func(c *settings.Config) { c.Charts.Interval = time.Millisecond },
		func(c *settings.Config) { c.Charts.FlushInterval = 0 },
		func(c *settings.Config) { c.Charts.Queue = "unconsumed" },
		func(c *settings.Config) { c.Charts.Timeout = time.Millisecond },
		func(c *settings.Config) { c.Charts.Retention = 0 },
		func(c *settings.Config) { c.Charts.MaxRetry = -1 },
		func(c *settings.Config) { c.Charts.History.MinuteKeep = 0 },
		func(c *settings.Config) { c.Charts.History.MinuteKeep += time.Second },
		func(c *settings.Config) { c.Charts.History.HourKeep = c.Charts.History.MinuteKeep },
		func(c *settings.Config) { c.Charts.History.CompactionInterval = 0 },
		func(c *settings.Config) { c.Charts.History.CompactionInterval = time.Millisecond },
	} {
		invalid := cfg
		change(&invalid)
		if err := invalid.Validate(); err == nil {
			t.Fatal("invalid HTTP policy accepted")
		}
	}
	path := sample(t)
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	contents = []byte(strings.NewReplacer("default_limit: 50", "default_limit: 3", "max_limit: 250", "max_limit: 8",
		"max_batch_size: 250", "max_batch_size: 7", "request_timeout: 5s", "request_timeout: 1s",
		"max_body_bytes: 65536", "max_body_bytes: 1024", "pricing_scope: pricing", "pricing_scope: custom-pricing",
		"engine:\n  configuration_cache_ttl: 30s", "engine:\n  configuration_cache_ttl: 3s",
		"migration_timeout: 30s", "migration_timeout: 3s",
		"calculator:\n  configuration_cache_ttl: 30s\n  queue: pricing\n  timeout: 30s\n  max_retry: 0\n  retention: 24h",
		"calculator:\n  configuration_cache_ttl: 3s\n  queue: sources\n  timeout: 7s\n  max_retry: 2\n  retention: 2h",
		"bubbles:\n  queue: pricing\n  timeout: 30s\n  max_retry: 0\n  retention: 24h",
		"bubbles:\n  queue: sources\n  timeout: 9s\n  max_retry: 3\n  retention: 3h").Replace(string(contents)))
	if err := os.WriteFile(path, contents, 0600); err != nil {
		t.Fatal(err)
	}
	custom, err := settings.Load(path)
	if err != nil || custom.HTTP.DefaultLimit != 3 || custom.HTTP.MaxLimit != 8 || custom.HTTP.MaxBatchSize != 7 ||
		custom.HTTP.RequestTimeout != time.Second || custom.HTTP.MaxBodyBytes != 1024 || custom.Auth.PricingScope != "custom-pricing" ||
		custom.Postgres.MigrationTimeout != 3*time.Second || custom.Engine.ConfigurationCacheTTL != 3*time.Second ||
		custom.Calculator.ConfigurationCacheTTL != 3*time.Second || custom.Calculator.Queue != "sources" || custom.Calculator.Timeout != 7*time.Second || custom.Calculator.MaxRetry != 2 || custom.Calculator.Retention != 2*time.Hour ||
		custom.Bubbles.Queue != "sources" || custom.Bubbles.Timeout != 9*time.Second || custom.Bubbles.MaxRetry != 3 || custom.Bubbles.Retention != 3*time.Hour {
		t.Fatalf("HTTP policy was not loaded from YAML: %v", err)
	}
}

func TestChartPeriodsAreConfiguredAndBounded(t *testing.T) {
	cfg, err := settings.Load(sample(t))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Charts.Periods["daily"].Span != 24*time.Hour || cfg.Charts.Periods["yearly"].Interval != 24*time.Hour {
		t.Fatal("chart periods were not read from YAML")
	}
	if cfg.Charts.History.MinuteKeep != 30*24*time.Hour || cfg.Charts.History.HourKeep != 365*24*time.Hour || cfg.Charts.History.CompactionInterval != time.Minute {
		t.Fatal("chart history policy was not loaded from YAML")
	}
	if cfg.Charts.Periods["archive"].Months != 60 {
		t.Fatal("archive duration was not loaded from YAML")
	}
	for _, periods := range []map[string]settings.ChartPeriodConfig{
		nil,
		{" ": {Span: time.Hour, Interval: time.Minute}},
		{"daily ": {Span: time.Hour, Interval: time.Minute}},
		{"daily": {Interval: time.Minute}},
		{"daily": {Span: time.Hour}},
		{"daily": {Span: -time.Hour, Interval: time.Minute}},
		{"daily": {Span: time.Hour, Interval: 30 * time.Second}},
		{"daily": {Span: time.Hour + time.Second, Interval: time.Minute}},
		{"yearly": {Span: 365 * 24 * time.Hour, Interval: 365 * 24 * time.Hour}},
		{"too_detailed": {Span: 180 * 24 * time.Hour, Interval: 30 * time.Minute}},
		{"unaligned_hours": {Span: 60 * 24 * time.Hour, Interval: 90 * time.Minute}},
		{"beyond_hourly_archive": {Span: 730 * 24 * time.Hour, Interval: 24 * time.Hour}},
		{"archive": {Months: -1}},
		{"archive": {Months: 60, Span: time.Hour}},
		{"archive": {Months: 60, Interval: time.Hour}},
		{"archive": {Months: 600000}},
	} {
		invalid := cfg
		invalid.Charts.Periods = periods
		if err := invalid.Validate(); err == nil {
			t.Fatal("invalid chart periods accepted", periods)
		}
	}
	tooSmall := cfg
	tooSmall.Charts.MaxReadCandles = 100000
	if err := tooSmall.Validate(); err == nil {
		t.Fatal("yearly chart exceeds read bound but startup accepted it")
	}
	cfg.Charts.Periods = map[string]settings.ChartPeriodConfig{"ten_days": {Span: 240 * time.Hour, Interval: 4 * time.Hour}}
	if err := cfg.Validate(); err != nil {
		t.Fatal("configured custom chart type rejected", err)
	}
	cfg.Charts.Periods = map[string]settings.ChartPeriodConfig{"long_term": {Months: 120}}
	if err := cfg.Validate(); err != nil {
		t.Fatal("configured calendar chart type rejected", err)
	}
}
