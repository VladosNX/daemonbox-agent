package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/daemonbox/daemonbox-agent/internal/config"
	"github.com/daemonbox/daemonbox-agent/internal/server"
)

var (
	version = "0.1.0"
)

func main() {
	configPath := flag.String("config", "", "Path to JSON configuration file")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("daemonbox-agent version %s\n", version)
		os.Exit(0)
	}

	// Load configuration.
	cfg, err := config.Load(*configPath)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "FATAL: %v\n", err)
		os.Exit(1)
	}

	// Initialize structured logger.
	var logger *slog.Logger
	level := parseLogLevel(cfg.LogLevel)
	handlerOpts := &slog.HandlerOptions{Level: level}

	if cfg.LogFormat == "json" {
		logger = slog.New(slog.NewJSONHandler(os.Stdout, handlerOpts))
	} else {
		logger = slog.New(slog.NewTextHandler(os.Stdout, handlerOpts))
	}
	slog.SetDefault(logger)

	logger.Info("daemonbox-agent initializing",
		slog.String("version", version),
		slog.String("socket_type", cfg.SocketType),
		slog.String("socket_address", cfg.SocketAddress),
		slog.Int("allowed_paths", len(cfg.AllowedPaths),
		))

	// Build the HTTP handler with all middleware and routes.
	handler := server.NewRouter(cfg, logger)

	// Create and start the HTTP server on the configured transport.
	srv, err := server.New(cfg.SocketType, cfg.SocketAddress, cfg.SocketMode, handler, logger)
	if err != nil {
		logger.Error("failed to create server", slog.String("error", err.Error()))
		os.Exit(1)
	}

	// Trap SIGINT and SIGTERM for graceful shutdown.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		sig := <-sigCh
		logger.Info("received signal, shutting down", slog.String("signal", sig.String()))
		if err := srv.Shutdown(); err != nil {
			logger.Error("shutdown error", slog.String("error", err.Error()))
			os.Exit(1)
		}
	}()

	// Start the server (blocks until shutdown).
	if err := srv.Start(); err != nil {
		logger.Error("server error", slog.String("error", err.Error()))
		os.Exit(1)
	}

	logger.Info("daemonbox-agent stopped")
}

func parseLogLevel(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "info":
		return slog.LevelInfo
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
