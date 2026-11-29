package main

import (
	"context"
	"flag"
	"log/slog"
	"os"

	"github.com/PapilioVPN/price-api/internal/platform/httpserver"
	"github.com/PapilioVPN/price-api/internal/settings"
)

func main() {
	path := flag.String("config", "/app/config.yml", "Application configuration YAML")
	flag.Parse()
	cfg, err := settings.Load(*path)
	if err == nil {
		err = httpserver.CheckHealth(context.Background(), cfg.Health.URL, cfg.Health.CheckTimeout)
	}
	if err != nil {
		slog.Error("container health check failed", "error", err)
		os.Exit(1)
	}
}
