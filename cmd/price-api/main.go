package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/PapilioVPN/price-api/internal/bootstrap"
	"github.com/PapilioVPN/price-api/internal/settings"
)

func main() {
	path := flag.String("config", "config.yml", "Application configuration YAML")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg, err := settings.Load(*path)
	if err == nil {
		err = bootstrap.Run(ctx, cfg)
	}
	if err != nil {
		slog.Error("price-api stopped", "error", err)
		os.Exit(1)
	}
}
