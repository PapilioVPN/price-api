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
	if flag.NArg() != 0 {
		slog.Error("unexpected migration arguments; use -config PATH")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg, err := settings.Load(*path)
	if err == nil {
		err = bootstrap.Migrate(ctx, cfg)
	}
	if err != nil {
		slog.Error("postgres migration failed", "error", err)
		os.Exit(1)
	}
}
