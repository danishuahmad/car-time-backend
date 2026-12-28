// Package server contains the HTTP routes and the server's lifecycle.
package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/danishuahmad/car-time-backend/internal/cars"
	"github.com/danishuahmad/car-time-backend/internal/docs"
)

// ShutdownTimeout is how long running requests get to finish on shutdown.
const ShutdownTimeout = 10 * time.Second

// readHeaderTimeout stops slow clients from holding connections open.
const readHeaderTimeout = 5 * time.Second

// NewHandler returns the handler for all routes. Each car search gives source
// up to searchTimeout to answer.
func NewHandler(logger *slog.Logger, source cars.Source, searchTimeout time.Duration) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if _, err := io.WriteString(w, `{"status":"ok"}`); err != nil {
			logger.ErrorContext(r.Context(), "write health response", "error", err)
		}
	})
	mux.Handle("GET /cars/search", cars.NewSearchHandler(logger, source, searchTimeout))
	mux.Handle("GET /openapi.json", docs.NewOpenAPIHandler(logger))
	mux.Handle("GET /docs", docs.NewPageHandler(logger))
	// {$} limits the redirect to /docs/ itself, so unknown paths below it
	// return 404.
	mux.Handle("GET /docs/{$}", http.RedirectHandler("/docs", http.StatusTemporaryRedirect))
	mux.Handle("GET /docs/swagger-ui.css", docs.NewStylesheetHandler(logger))
	mux.Handle("GET /docs/swagger-ui-bundle.js", docs.NewScriptHandler(logger))
	return mux
}

// Serve handles requests on ln until ctx is cancelled or the server fails.
// On cancellation it stops accepting connections and waits up to
// shutdownTimeout for running requests. It returns nil if they all finished.
// It always closes ln.
func Serve(ctx context.Context, ln net.Listener, handler http.Handler, logger *slog.Logger, shutdownTimeout time.Duration) error {
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()
	logger.Info("server listening", "address", ln.Addr().String())

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve HTTP: %w", err)
	case <-ctx.Done():
	}

	logger.Info("server shutting down", "timeout", shutdownTimeout.String())
	// ctx is already cancelled, so the time limit needs a fresh context.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return errors.Join(fmt.Errorf("shut down server: %w", err), srv.Close())
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve HTTP: %w", err)
	}
	logger.Info("server stopped")
	return nil
}
