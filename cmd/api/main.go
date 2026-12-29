// Command api runs the Car Time HTTP server.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/danishuahmad/car-time-backend/internal/cars"
	"github.com/danishuahmad/car-time-backend/internal/carstore"
	"github.com/danishuahmad/car-time-backend/internal/config"
	"github.com/danishuahmad/car-time-backend/internal/server"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(logger); err != nil {
		logger.Error("server failed", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	store, err := carstore.Open(cfg.CarsFile)
	if err != nil {
		return fmt.Errorf("open car store: %w", err)
	}

	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.Port))
	if err != nil {
		return fmt.Errorf("open port %d: %w", cfg.Port, err)
	}

	handler := server.NewHandler(logger, cars.NewSource(store), cars.SearchTimeout)
	return server.Serve(ctx, ln, handler, logger, server.ShutdownTimeout)
}
