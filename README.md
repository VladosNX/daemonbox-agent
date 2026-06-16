# daemonbox-agent

**daemonbox-agent** is a lightweight, secure, local-only HTTP daemon for controlling Linux system services, power management, filesystem operations, and system monitoring. It is a core component of the [daemonbox](https://github.com/daemonbox/daemonbox) local control panel ecosystem.

Designed for Raspberry Pi and any Linux machine. Single compiled binary, zero runtime dependencies.

## Features

| Module   | Endpoints                            | Description                          |
|----------|--------------------------------------|--------------------------------------|
| systemd  | `GET|POST /api/systemd/*`            | List, start, stop, restart, enable, disable services, fetch logs |
| power    | `POST /api/power/*`, `GET /api/power/uptime` | Reboot, shutdown, cancel shutdown, uptime |
| fs       | `GET|POST /api/fs/*`                 | Sandboxed filesystem: list, read, write, create, delete, rename |
| system   | `GET /api/system/*`                  | CPU, RAM, disk, temperature, load, hostname |

## Quick Start

```bash
# Build
make build

# Full system installation
sudo make install-full

# Edit config and set auth token
sudo $EDITOR /etc/daemonbox-agent/daemonbox-agent.conf

# Start the service
sudo systemctl start daemonbox-agent
sudo systemctl status daemonbox-agent
```

## API Reference

Authenticated endpoints require the header (auth is optional — skip `auth_token` in config for local-only no-auth mode):
```
X-DAEMONBOX-TOKEN: <your-auth-token>
```
If no `auth_token` is configured, all requests pass through without authentication.

### Health check (no auth)
```
GET /health
→ {"status":"ok"}
```

### Systemd
```
GET  /api/systemd?pattern=ssh*     # List services (optional glob pattern)
POST /api/systemd/{name}/start     # Start a service
POST /api/systemd/{name}/stop      # Stop a service
POST /api/systemd/{name}/restart   # Restart a service
POST /api/systemd/{name}/enable    # Enable a service
POST /api/systemd/{name}/disable   # Disable a service
GET  /api/systemd/{name}/status    # Detailed service status
GET  /api/systemd/{name}/logs?lines=50  # Recent journalctl logs
```

### Power
```
POST /api/power/reboot             # Reboot the system
POST /api/power/shutdown           # Shutdown the system
POST /api/power/shutdown/cancel    # Cancel pending shutdown
GET  /api/power/uptime             # Uptime and boot time
```

### Filesystem (sandboxed)
```
GET  /api/fs/list?path=/etc                  # List directory
GET  /api/fs/read?path=/etc/hostname         # Read file contents
POST /api/fs/write          {"path":"...","content":"..."}  # Write file
POST /api/fs/create-file    {"path":"..."}                  # Create file
POST /api/fs/create-dir     {"path":"..."}                  # Create directory
POST /api/fs/delete         {"path":"..."}                  # Delete file/directory
POST /api/fs/rename         {"old_path":"...","new_path":"..."}  # Rename
```

### System
```
GET /api/system            # All system info (CPU, RAM, disk, temp, load)
GET /api/system/cpu        # CPU usage only
GET /api/system/memory     # Memory usage only
GET /api/system/disk       # Disk usage only
GET /api/system/load       # Load averages only
GET /api/system/temperature # Temperature only
```

## Configuration

Configuration is loaded from a JSON file and overlaid with environment variables.

### Config file (`/etc/daemonbox-agent/daemonbox-agent.conf`):

Both TCP and UNIX socket transports are supported.

**UNIX socket** (default):
```json
{
    "socket_type": "unix",
    "socket_address": "/var/run/daemonbox/agent.sock",
    "socket_mode": "0660",
    "auth_token": "your-secure-token-here-min-16-chars",
    "allowed_paths": ["/etc", "/home", "/opt", "/var/log"],
    "log_format": "text",
    "log_level": "info"
}
```

**TCP:**
```json
{
    "socket_type": "tcp",
    "socket_address": "127.0.0.1:8443",
    "auth_token": "your-secure-token-here-min-16-chars",
    "allowed_paths": ["/etc", "/home", "/opt", "/var/log"],
    "log_format": "text",
    "log_level": "info"
}
```

### Environment variable overrides:
| Variable                     | Overrides             |
|------------------------------|-----------------------|
| `DAEMONBOX_SOCKET_TYPE`      | `socket_type`         |
| `DAEMONBOX_SOCKET_ADDRESS`   | `socket_address`      |
| `DAEMONBOX_SOCKET_MODE`      | `socket_mode`         |
| `DAEMONBOX_BIND_ADDRESS`     | (deprecated) same as `socket_address` with `socket_type=tcp` |
| `DAEMONBOX_AUTH_TOKEN`       | `auth_token`          |
| `DAEMONBOX_ALLOWED_PATHS`    | `allowed_paths` (colon-separated) |
| `DAEMONBOX_LOG_FORMAT`       | `log_format`          |
| `DAEMONBOX_LOG_LEVEL`        | `log_level`           |

### Backward compatibility

Configs using the old `bind_address` field or `DAEMONBOX_BIND_ADDRESS` env var continue to work — they are automatically migrated to `socket_type: "tcp"` with the corresponding `socket_address`. Without these legacy fields, the default is UNIX socket transport.

## Build Targets

```bash
make build              # Native build
make build-all          # Cross-compile for all Linux targets
make build-linux-amd64  # x86_64
make build-linux-arm64  # ARM64 (aarch64)
make build-linux-arm    # ARMv6 (Raspberry Pi Zero/1)
make build-linux-386    # 32-bit x86
```

## Security

- **Local-only by default**: listens on a UNIX socket at `/var/run/daemonbox/agent.sock` with filesystem permissions, or can be configured for TCP on `127.0.0.1:8443`
- **Optional token authentication**: shared secret via `X-DAEMONBOX-TOKEN` header (constant-time comparison). Leave `auth_token` empty or unset to skip auth entirely.
- **Filesystem sandbox**: all FS operations restricted to configurable allowlist
- **Panic recovery**: middleware catches panics, logs stack trace, returns 500
- **Context timeouts**: all system commands bound by context deadlines
- **systemd hardening**: `NoNewPrivileges`, `ProtectSystem=full`, bounded capabilities
- **Minimal attack surface**: single binary, no external dependencies

## Architecture

```
cmd/daemonbox-agent/main.go     — Entry point, signal handling
internal/
  config/                       — Configuration loading
  middleware/                   — Auth, logging, panic recovery
  server/                       — HTTP server + chi router
  systemd/                      — systemd / journalctl wrapper
  fs/                           — Sandboxed filesystem operations
  power/                        — Reboot / shutdown / uptime
  system/                       — CPU, RAM, disk, temperature, load
```

## License

MIT
