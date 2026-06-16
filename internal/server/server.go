package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Server wraps the HTTP server with graceful shutdown support.
type Server struct {
	srv        *http.Server
	listener   net.Listener
	socketPath string // non-empty when listening on a UNIX socket
	logger     *slog.Logger
}

// New creates a new Server.
//   socketType: "tcp" or "unix"
//   socketAddress: "host:port" for TCP, "/path/to/socket" for UNIX
//   socketMode: octal file mode string (e.g. "0660"), only used for UNIX sockets
func New(socketType, socketAddress, socketMode string, handler http.Handler, logger *slog.Logger) (*Server, error) {
	var (
		listener   net.Listener
		socketPath string
	)

	switch socketType {
	case "unix":
		// Ensure the parent directory exists.
		dir := filepath.Dir(socketAddress)
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, fmt.Errorf("creating socket directory %s: %w", dir, err)
		}
		// Remove any stale socket file from a previous run.
		if err := os.Remove(socketAddress); err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("removing stale socket %s: %w", socketAddress, err)
		}
		l, err := net.Listen("unix", socketAddress)
		if err != nil {
			return nil, fmt.Errorf("listening on unix socket %s: %w", socketAddress, err)
		}
		// Apply socket file permissions.
		if socketMode != "" {
			mode, err := strconv.ParseUint(socketMode, 8, 32)
			if err != nil {
				l.Close()
				return nil, fmt.Errorf("invalid socket_mode %q: %w", socketMode, err)
			}
			if err := os.Chmod(socketAddress, os.FileMode(mode)); err != nil {
				l.Close()
				return nil, fmt.Errorf("setting socket permissions: %w", err)
			}
		}
		listener = l
		socketPath = socketAddress

	default: // "tcp"
		l, err := net.Listen("tcp", socketAddress)
		if err != nil {
			return nil, fmt.Errorf("listening on tcp %s: %w", socketAddress, err)
		}
		listener = l
	}

	return &Server{
		srv: &http.Server{
			Handler:      handler,
			ReadTimeout:  15 * time.Second,
			WriteTimeout: 30 * time.Second,
			IdleTimeout:  60 * time.Second,
		},
		listener:   listener,
		socketPath: socketPath,
		logger:     logger,
	}, nil
}

// Start begins serving HTTP requests on the pre-configured listener.
// Blocks until the server is shut down via Shutdown.
func (s *Server) Start() error {
	s.logger.Info("daemonbox-agent starting",
		slog.String("listen", s.listener.Addr().String()),
	)
	if err := s.srv.Serve(s.listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Shutdown gracefully shuts down the server with a 15-second timeout
// and removes the UNIX socket file if applicable.
func (s *Server) Shutdown() error {
	s.logger.Info("daemonbox-agent shutting down")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	err := s.srv.Shutdown(ctx)

	// Clean up UNIX socket file from the filesystem.
	if s.socketPath != "" {
		if removeErr := os.Remove(s.socketPath); removeErr != nil && !os.IsNotExist(removeErr) {
			s.logger.Error("failed to remove socket file",
				slog.String("path", s.socketPath),
				slog.String("error", removeErr.Error()),
			)
		}
	}

	return err
}
