package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-cwa-mcp/internal/config"
	"github.com/minchao/go-cwa-mcp/internal/cwaadapter"
	"github.com/minchao/go-cwa-mcp/internal/mcpserver"
)

var version = "dev"

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "cwa-mcp: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, usageOut io.Writer) error {
	cfg, err := config.LoadWithUsage(args, os.Getenv, usageOut)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	// All logs MUST go to stderr so stdout remains clean JSON-RPC in stdio mode.
	logger := newLogger(cfg)

	if cfg.APIKey == "" {
		logger.Warn("CWA_API_KEY is not set; MCP discovery works, but CWA API tool calls will fail until CWA_API_KEY is configured")
	}
	if warn := cfg.TimeoutWarning(); warn != "" {
		logger.Warn(warn)
	}

	adapter, err := cwaadapter.NewClient(cwaadapter.Options{
		APIKey:         cfg.APIKey,
		BaseURL:        cfg.BaseURL,
		Timeout:        cfg.Timeout,
		CacheEnabled:   cfg.CacheEnabled,
		CacheMaxBytes:  cfg.CacheMaxBytes,
		MaxConcurrency: cfg.MaxConcurrency,
		Logger:         logger,
	})
	if err != nil {
		return err
	}

	server := mcpserver.New(adapter, mcpserver.Options{
		Version:     version,
		Toolsets:    cfg.Toolsets,
		Logger:      logger,
		ToolTimeout: cfg.ToolTimeout(),
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch cfg.Transport {
	case config.TransportStdio:
		logger.Info("starting go-cwa-mcp server", "transport", "stdio", "version", version)
		return server.Run(ctx, &mcp.StdioTransport{})

	case config.TransportHTTP:
		var draining atomic.Bool
		handler := mcpserver.NewHTTPHandler(server, mcpserver.HTTPOptions{
			Version:                    version,
			AuthToken:                  cfg.AuthToken,
			Logger:                     logger,
			DisableLocalhostProtection: cfg.DisableLocalhostProtection,
			Draining:                   draining.Load,
		})

		ln, err := net.Listen("tcp", cfg.Addr)
		if err != nil {
			return fmt.Errorf("listen on %s: %w", cfg.Addr, err)
		}
		logger.Info("starting go-cwa-mcp server",
			"transport", "http",
			"addr", ln.Addr().String(),
			"stateless", true,
			"auth_enabled", cfg.AuthToken != "",
			"localhost_protection", !cfg.DisableLocalhostProtection,
			"shutdown_delay", cfg.ShutdownDelay.String(),
			"version", version,
		)
		return serveHTTP(ctx, ln, handler, &draining, cfg.ShutdownDelay, cfg.ShutdownTimeout, logger)

	default:
		return fmt.Errorf("unsupported transport %q", cfg.Transport)
	}
}

func newLogger(cfg *config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.LogFormat == config.LogFormatJSON {
		return slog.New(slog.NewJSONHandler(os.Stderr, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stderr, opts))
}

// serveHTTP serves handler on ln until ctx is cancelled (SIGTERM/SIGINT), then drains:
//  1. mark draining so /readyz returns 503 while still serving requests for shutdownDelay,
//     giving Kubernetes time to remove the pod from Service endpoints;
//  2. stop accepting connections and wait up to shutdownTimeout for in-flight requests.
func serveHTTP(ctx context.Context, ln net.Listener, handler http.Handler, draining *atomic.Bool, shutdownDelay, shutdownTimeout time.Duration, logger *slog.Logger) error {
	httpServer := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	draining.Store(true)
	if shutdownDelay > 0 {
		logger.Info("draining: readiness now failing, still serving requests", "delay", shutdownDelay.String())
		timer := time.NewTimer(shutdownDelay)
		select {
		case <-timer.C:
		case err := <-errCh:
			timer.Stop()
			return err
		}
	}

	logger.Info("shutting down HTTP server", "timeout", shutdownTimeout.String())
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	return <-errCh
}
