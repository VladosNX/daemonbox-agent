package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"
)

// Server wraps the HTTP server with graceful shutdown support.
type Server struct {
	srv    *http.Server
	logger *slog.Logger
}

// New creates a new Server with the given address, handler, and logger.
func New(addr string, handler http.Handler, logger *slog.Logger) *Server {
	return &Server{
		srv: &http.Server{
			Addr:         addr,
			Handler:      handler,
			ReadTimeout:  15 * time.Second,
			WriteTimeout: 30 * time.Second,
			IdleTimeout:  60 * time.Second,
		},
		logger: logger,
	}
}

// Start begins listening and serving HTTP requests. Blocks until the server
// is shut down via Shutdown.
func (s *Server) Start() error {
	s.logger.Info("daemonbox-agent starting", slog.String("listen", s.srv.Addr))
	if err := s.srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Shutdown gracefully shuts down the server with a 15-second timeout.
func (s *Server) Shutdown() error {
	s.logger.Info("daemonbox-agent shutting down")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return s.srv.Shutdown(ctx)
}
