// Command server runs the geofencing & vehicle tracking API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/geofence-tracker/backend/internal/config"
	"github.com/geofence-tracker/backend/internal/httpapi"
	"github.com/geofence-tracker/backend/internal/realtime"
	"github.com/geofence-tracker/backend/internal/store"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()
	log.Info("database ready, migrations applied")

	hub := realtime.NewHub(log, func(origin string) bool {
		return httpapi.OriginAllowed(cfg.AllowedOrigins, origin)
	})
	go hub.Run()
	defer hub.Close()

	api := httpapi.New(st, hub, log, httpapi.Options{
		AllowedOrigins:        cfg.AllowedOrigins,
		APIKey:                cfg.APIKey,
		LocationRatePerSec:    cfg.LocationRatePerSec,
		LocationBurst:         cfg.LocationBurst,
		TrustProxyHeaders:     cfg.TrustProxyHeaders,
		AlwaysAlertRestricted: cfg.AlwaysAlertRestricted,
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           api.Handler(hub),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
		// No WriteTimeout: it would cut long-lived WebSocket connections.
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", srv.Addr, "auth", cfg.APIKey != "")
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	hub.Close() // WebSockets are hijacked, so Shutdown does not wait for them
	return srv.Shutdown(shutdownCtx)
}
