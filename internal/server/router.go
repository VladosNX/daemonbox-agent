package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/daemonbox/daemonbox-agent/internal/config"
	"github.com/daemonbox/daemonbox-agent/internal/fs"
	"github.com/daemonbox/daemonbox-agent/internal/middleware"
	"github.com/daemonbox/daemonbox-agent/internal/power"
	"github.com/daemonbox/daemonbox-agent/internal/system"
	"github.com/daemonbox/daemonbox-agent/internal/systemd"
	"github.com/go-chi/chi/v5"
)

// jsonResponse writes a JSON response with the given status code.
func jsonResponse(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if data != nil {
		_ = json.NewEncoder(w).Encode(data)
	}
}

// jsonError writes a JSON error response.
func jsonError(w http.ResponseWriter, status int, msg string) {
	jsonResponse(w, status, map[string]string{"error": msg})
}

// NewRouter builds the chi router with all middleware and API routes.
func NewRouter(cfg *config.Config, logger *slog.Logger) http.Handler {
	r := chi.NewRouter()

	// Global middleware (applied to all routes).
	r.Use(middleware.Recovery(logger))
	r.Use(middleware.Logger(logger))

	// Health check (no auth required).
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// Authenticated API routes.
	api := chi.NewRouter()
	api.Use(middleware.Authenticate(cfg.AuthToken))

	api.Route("/api", func(api chi.Router) {

		// ─── systemd ─────────────────────────────────────────────────────
		systemdMgr, err := systemd.NewManager()
		if err != nil {
			logger.Error("failed to create systemd manager", slog.String("error", err.Error()))
		} else {
			api.Route("/systemd", func(r chi.Router) {
				// List services (optional ?pattern=... query param).
				r.Get("/", func(w http.ResponseWriter, r *http.Request) {
					pattern := r.URL.Query().Get("pattern")
					services, err := systemdMgr.ListServices(r.Context(), pattern)
					if err != nil {
						logger.Error("systemd list failed", slog.String("error", err.Error()))
						jsonError(w, http.StatusInternalServerError, err.Error())
						return
					}
					jsonResponse(w, http.StatusOK, map[string]interface{}{
						"services": services,
						"count":    len(services),
					})
				})

				// Service control actions.
				r.Post("/{name}/start", func(w http.ResponseWriter, r *http.Request) {
					name := chi.URLParam(r, "name")
					if err := systemdMgr.StartService(r.Context(), name); err != nil {
						jsonError(w, http.StatusInternalServerError, err.Error())
						return
					}
					jsonResponse(w, http.StatusOK, map[string]string{"status": "started", "service": name})
				})

				r.Post("/{name}/stop", func(w http.ResponseWriter, r *http.Request) {
					name := chi.URLParam(r, "name")
					if err := systemdMgr.StopService(r.Context(), name); err != nil {
						jsonError(w, http.StatusInternalServerError, err.Error())
						return
					}
					jsonResponse(w, http.StatusOK, map[string]string{"status": "stopped", "service": name})
				})

				r.Post("/{name}/restart", func(w http.ResponseWriter, r *http.Request) {
					name := chi.URLParam(r, "name")
					if err := systemdMgr.RestartService(r.Context(), name); err != nil {
						jsonError(w, http.StatusInternalServerError, err.Error())
						return
					}
					jsonResponse(w, http.StatusOK, map[string]string{"status": "restarted", "service": name})
				})

				r.Post("/{name}/enable", func(w http.ResponseWriter, r *http.Request) {
					name := chi.URLParam(r, "name")
					if err := systemdMgr.EnableService(r.Context(), name); err != nil {
						jsonError(w, http.StatusInternalServerError, err.Error())
						return
					}
					jsonResponse(w, http.StatusOK, map[string]string{"status": "enabled", "service": name})
				})

				r.Post("/{name}/disable", func(w http.ResponseWriter, r *http.Request) {
					name := chi.URLParam(r, "name")
					if err := systemdMgr.DisableService(r.Context(), name); err != nil {
						jsonError(w, http.StatusInternalServerError, err.Error())
						return
					}
					jsonResponse(w, http.StatusOK, map[string]string{"status": "disabled", "service": name})
				})

				// Service status and logs.
				r.Get("/{name}/status", func(w http.ResponseWriter, r *http.Request) {
					name := chi.URLParam(r, "name")
					status, err := systemdMgr.GetServiceStatus(r.Context(), name)
					if err != nil {
						jsonError(w, http.StatusInternalServerError, err.Error())
						return
					}
					jsonResponse(w, http.StatusOK, status)
				})

				r.Get("/{name}/logs", func(w http.ResponseWriter, r *http.Request) {
					name := chi.URLParam(r, "name")
					lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
					logs, err := systemdMgr.GetServiceLogs(r.Context(), name, lines)
					if err != nil {
						jsonError(w, http.StatusInternalServerError, err.Error())
						return
					}
					jsonResponse(w, http.StatusOK, map[string]string{
						"service": name,
						"logs":    logs,
					})
				})
			})
		}

		// ─── power ───────────────────────────────────────────────────────
		pwr := power.NewManager()
		api.Route("/power", func(r chi.Router) {
			r.Post("/reboot", func(w http.ResponseWriter, r *http.Request) {
				if err := pwr.Reboot(r.Context()); err != nil {
					jsonError(w, http.StatusInternalServerError, err.Error())
					return
				}
				jsonResponse(w, http.StatusOK, map[string]string{"status": "reboot initiated"})
			})

			r.Post("/shutdown", func(w http.ResponseWriter, r *http.Request) {
				if err := pwr.Shutdown(r.Context()); err != nil {
					jsonError(w, http.StatusInternalServerError, err.Error())
					return
				}
				jsonResponse(w, http.StatusOK, map[string]string{"status": "shutdown initiated"})
			})

			r.Post("/shutdown/cancel", func(w http.ResponseWriter, r *http.Request) {
				if err := pwr.ShutdownCancel(r.Context()); err != nil {
					jsonError(w, http.StatusInternalServerError, err.Error())
					return
				}
				jsonResponse(w, http.StatusOK, map[string]string{"status": "shutdown cancelled"})
			})

			r.Get("/uptime", func(w http.ResponseWriter, r *http.Request) {
				uptime, err := pwr.GetUptime(r.Context())
				if err != nil {
					jsonError(w, http.StatusInternalServerError, err.Error())
					return
				}
				jsonResponse(w, http.StatusOK, uptime)
			})
		})

		// ─── filesystem ──────────────────────────────────────────────────
		sandbox, err := fs.NewSandbox(cfg.AllowedPaths)
		if err != nil {
			logger.Error("failed to create filesystem sandbox", slog.String("error", err.Error()))
		} else {
			api.Route("/fs", func(r chi.Router) {
				// List directory contents.
				r.Get("/list", func(w http.ResponseWriter, r *http.Request) {
					path := r.URL.Query().Get("path")
					if path == "" {
						path = "/"
					}
					entries, err := sandbox.ListDir(path)
					if err != nil {
						jsonError(w, http.StatusBadRequest, err.Error())
						return
					}
					jsonResponse(w, http.StatusOK, map[string]interface{}{
						"path":    path,
						"entries": entries,
						"count":   len(entries),
					})
				})

				// Read file contents.
				r.Get("/read", func(w http.ResponseWriter, r *http.Request) {
					path := r.URL.Query().Get("path")
					if path == "" {
						jsonError(w, http.StatusBadRequest, "path query parameter is required")
						return
					}
					content, err := sandbox.ReadFile(path)
					if err != nil {
						jsonError(w, http.StatusBadRequest, err.Error())
						return
					}
					jsonResponse(w, http.StatusOK, map[string]string{
						"path":    path,
						"content": content,
					})
				})

				// Write file contents.
				r.Post("/write", func(w http.ResponseWriter, r *http.Request) {
					var req struct {
						Path    string `json:"path"`
						Content string `json:"content"`
					}
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						jsonError(w, http.StatusBadRequest, "invalid JSON body")
						return
					}
					if req.Path == "" {
						jsonError(w, http.StatusBadRequest, "path is required")
						return
					}
					if err := sandbox.WriteFile(req.Path, req.Content); err != nil {
						jsonError(w, http.StatusBadRequest, err.Error())
						return
					}
					jsonResponse(w, http.StatusOK, map[string]string{
						"path":   req.Path,
						"status": "written",
					})
				})

				// Create file.
				r.Post("/create-file", func(w http.ResponseWriter, r *http.Request) {
					var req struct {
						Path string `json:"path"`
					}
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						jsonError(w, http.StatusBadRequest, "invalid JSON body")
						return
					}
					if req.Path == "" {
						jsonError(w, http.StatusBadRequest, "path is required")
						return
					}
					if err := sandbox.CreateFile(req.Path); err != nil {
						jsonError(w, http.StatusBadRequest, err.Error())
						return
					}
					jsonResponse(w, http.StatusOK, map[string]string{
						"path":   req.Path,
						"status": "created",
					})
				})

				// Create directory.
				r.Post("/create-dir", func(w http.ResponseWriter, r *http.Request) {
					var req struct {
						Path string `json:"path"`
					}
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						jsonError(w, http.StatusBadRequest, "invalid JSON body")
						return
					}
					if req.Path == "" {
						jsonError(w, http.StatusBadRequest, "path is required")
						return
					}
					if err := sandbox.CreateDir(req.Path); err != nil {
						jsonError(w, http.StatusBadRequest, err.Error())
						return
					}
					jsonResponse(w, http.StatusOK, map[string]string{
						"path":   req.Path,
						"status": "created",
					})
				})

				// Delete file or directory.
				r.Post("/delete", func(w http.ResponseWriter, r *http.Request) {
					var req struct {
						Path string `json:"path"`
					}
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						jsonError(w, http.StatusBadRequest, "invalid JSON body")
						return
					}
					if req.Path == "" {
						jsonError(w, http.StatusBadRequest, "path is required")
						return
					}
					if err := sandbox.Delete(req.Path); err != nil {
						jsonError(w, http.StatusBadRequest, err.Error())
						return
					}
					jsonResponse(w, http.StatusOK, map[string]string{
						"path":   req.Path,
						"status": "deleted",
					})
				})

				// Rename file or directory.
				r.Post("/rename", func(w http.ResponseWriter, r *http.Request) {
					var req struct {
						OldPath string `json:"old_path"`
						NewPath string `json:"new_path"`
					}
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						jsonError(w, http.StatusBadRequest, "invalid JSON body")
						return
					}
					if req.OldPath == "" || req.NewPath == "" {
						jsonError(w, http.StatusBadRequest, "old_path and new_path are required")
						return
					}
					if err := sandbox.Rename(req.OldPath, req.NewPath); err != nil {
						jsonError(w, http.StatusBadRequest, err.Error())
						return
					}
					jsonResponse(w, http.StatusOK, map[string]string{
						"old_path": req.OldPath,
						"new_path": req.NewPath,
						"status":   "renamed",
					})
				})
			})
		}

		// ─── system ──────────────────────────────────────────────────────
		collector := system.NewCollector()
		api.Route("/system", func(r chi.Router) {
			r.Get("/", func(w http.ResponseWriter, r *http.Request) {
				info, err := collector.Collect(r.Context())
				if err != nil {
					logger.Error("system info collection failed", slog.String("error", err.Error()))
					jsonError(w, http.StatusInternalServerError, "failed to collect system info")
					return
				}
				jsonResponse(w, http.StatusOK, info)
			})

			// Individual endpoints for convenience.
			r.Get("/cpu", func(w http.ResponseWriter, r *http.Request) {
				cpuUsage, err := getCPUHelper(r.Context())
				if err != nil {
					jsonError(w, http.StatusInternalServerError, err.Error())
					return
				}
				jsonResponse(w, http.StatusOK, map[string]float64{"cpu_usage_percent": cpuUsage})
			})

			r.Get("/memory", func(w http.ResponseWriter, r *http.Request) {
				info, err := collector.Collect(r.Context())
				if err != nil {
					jsonError(w, http.StatusInternalServerError, "failed to collect memory info")
					return
				}
				if info.Memory != nil {
					jsonResponse(w, http.StatusOK, info.Memory)
				} else {
					jsonError(w, http.StatusInternalServerError, "memory info unavailable")
				}
			})

			r.Get("/disk", func(w http.ResponseWriter, r *http.Request) {
				collector := system.NewCollector()
				info, err := collector.Collect(r.Context())
				if err != nil {
					jsonError(w, http.StatusInternalServerError, "failed to collect disk info")
					return
				}
				if info.Disk != nil {
					jsonResponse(w, http.StatusOK, info.Disk)
				} else {
					jsonError(w, http.StatusInternalServerError, "disk info unavailable")
				}
			})

			r.Get("/load", func(w http.ResponseWriter, r *http.Request) {
				load, err := system.GetLoadAvg()
				if err != nil {
					jsonError(w, http.StatusInternalServerError, err.Error())
					return
				}
				jsonResponse(w, http.StatusOK, load)
			})

			r.Get("/temperature", func(w http.ResponseWriter, r *http.Request) {
				temp, err := system.GetTemperature()
				if err != nil {
					jsonError(w, http.StatusNotFound, "temperature data not available: "+err.Error())
					return
				}
				jsonResponse(w, http.StatusOK, temp)
			})
		})
	})

	// Mount the authenticated router under the root.
	r.Mount("/", api)

	return r
}

// getCPUHelper is a convenience function that measures CPU usage.
func getCPUHelper(ctx context.Context) (float64, error) {
	collector := system.NewCollector()
	info, err := collector.Collect(ctx)
	if err != nil {
		return 0, err
	}
	return info.CPUUsage, nil
}
