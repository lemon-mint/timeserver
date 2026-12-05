package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/lemon-mint/timeserver/internal/config"
	"github.com/lemon-mint/timeserver/internal/leaps"
	"github.com/lemon-mint/timeserver/internal/server"
	"gosuda.org/gstime"
	"gosuda.org/gstime/clock"
)

//go:embed all:web/dist
var embeddedWeb embed.FS

func main() {
	if err := run(); err != nil {
		slog.Error("timeserver failed", "err", err)
		os.Exit(1)
	}
}

func run() error {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg, err := config.Load(os.Args[1:])
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}

	lh, err := leaps.LoadLeapHistory(cfg.LeapsFile)
	if err != nil {
		return fmt.Errorf("load leap history: %w", err)
	}

	cfgID, err := cfg.ConfigID()
	if err != nil {
		return fmt.Errorf("compute config ID: %w", err)
	}

	rawClock := clock.NewContinuityGuard(clock.NewSystemRawClock())
	svc := gstime.NewClockService(rawClock, lh, cfgID, cfg.GSTime.Assurance.MaxWidthNs)

	engine, err := gstime.NewSyncEngine(
		cfg.GSTime,
		svc,
		gstime.WithPollInterval(cfg.PollInterval),
		gstime.WithQueryTimeout(cfg.QueryTimeout),
	)
	if err != nil {
		return fmt.Errorf("create gstime sync engine: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := engine.Start(ctx); err != nil {
		return fmt.Errorf("start gstime sync engine: %w", err)
	}
	defer func() {
		if closeErr := engine.Close(); closeErr != nil {
			logger.Warn("sync engine close error", "err", closeErr)
		}
	}()

	var staticFS fs.FS
	if cfg.StaticDir != "" {
		staticFS = os.DirFS(cfg.StaticDir)
		logger.Info("serving static files from directory", "dir", cfg.StaticDir)
	} else {
		sub, subErr := fs.Sub(embeddedWeb, "web/dist")
		if subErr != nil {
			return fmt.Errorf("load embedded web/dist: %w", subErr)
		}
		staticFS = sub
	}

	for _, asset := range []string{"index.html", "gstime.wasm"} {
		if _, statErr := fs.Stat(staticFS, asset); statErr != nil {
			logger.Warn("expected static asset missing", "asset", asset, "err", statErr)
		}
	}

	srv := server.New(server.Options{
		Service:     svc,
		LeapHistory: lh,
		ConfigID:    cfgID,
		Sources:     cfg.GSTime.Sources,
		StaticFS:    staticFS,
	})

	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.ListenAddr, err)
	}

	httpServer := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("timeserver listening", "addr", ln.Addr().String(), "sources", len(cfg.GSTime.Sources))
		if serveErr := httpServer.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	case serveErr := <-errCh:
		if serveErr != nil {
			return fmt.Errorf("http server error: %w", serveErr)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Warn("http server graceful shutdown error", "err", err)
	}
	logger.Info("timeserver stopped")
	return nil
}
