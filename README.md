![DevOps Monitoring Tool](assets/banner.svg)

# DevOps Monitoring Tool

A small, dependency-free monitoring service written in Go. It collects
host metrics (CPU, memory, disk, load, uptime), polls HTTP endpoints
for health, evaluates alerting rules, keeps a JSON history, and
serves a live dashboard plus a REST API — all from a single binary
using only the Go standard library.

It is aimed at the gap between "nothing" and a full
Prometheus/Grafana stack: one small server, a home lab box, or a
handful of services you want to keep an eye on without operating a
monitoring platform.

![Dashboard mockup](assets/dashboard-mockup.svg)

*Illustrative mockup with sample values. The live dashboard renders
your host's real numbers.*

## Features

- **System metrics collector** — CPU utilisation (delta between
  `/proc/stat` samples, the correct way to measure it), memory from
  `/proc/meminfo` using `MemAvailable`, disk usage via `statfs`,
  load averages, uptime and process count. On non-Linux hosts the
  `/proc`-backed fields report zero and the runtime fields (cores,
  goroutines, Go version) still work, so it builds and runs
  everywhere.
- **HTTP health checks** — configured endpoints are polled
  concurrently with per-endpoint timeouts and optional expected
  status codes; latency and error detail are recorded.
- **Alerting rules engine** — utilisation thresholds for CPU,
  memory and disk (warning, escalating to critical at 95%),
  consecutive-failure detection so a single blip does not page you,
  and a per-rule cooldown so a sustained problem alerts once, not
  every cycle.
- **Metrics history** — every collection cycle (snapshot + health
  results + fired alerts) is stored in a JSON file with atomic
  writes and capped retention. No database to install.
- **REST API and dashboard** — JSON endpoints for metrics, health,
  history, alerts and config, plus an embedded dashboard
  (metric cards, history chart, endpoint table, recent alerts) that
  auto-refreshes. Assets ship inside the binary via `go:embed`.
- **Shell companions** — `scripts/collect.sh` prints a JSON metrics
  snapshot using only bash/awk/df, and `scripts/healthcheck.sh`
  polls URLs with a CI-friendly exit code. Handy in cron jobs,
  rescue shells and smoke tests where the binary is not installed.
- **Docker support** — multi-stage `Dockerfile` (non-root runtime,
  built-in `HEALTHCHECK`) and a `docker-compose.yml` with a named
  volume for history.
- **Tests** — unit tests for every package, including `/proc`
  parsers against fixtures, the alert engine against an injected
  clock, and the API against a real local HTTP server.

## Architecture

![Architecture diagram](assets/architecture.svg)

Each collection cycle runs the same pipeline: collect host metrics,
check endpoints, evaluate alert rules, persist the record, and serve
the result. The dashboard and API read from the same in-process
state and history store.

| Path | Responsibility |
| --- | --- |
| `cmd/monitor` | Entry point: flags, wiring, background ticker, graceful shutdown |
| `internal/config` | JSON configuration loading, defaults and validation |
| `internal/metrics` | `/proc` parsers and the host metrics collector |
| `internal/health` | Concurrent HTTP health checker |
| `internal/alerts` | Threshold / failure-streak / cooldown rules engine |
| `internal/store` | Atomic JSON-file history store |
| `internal/api` | REST API, dashboard serving, request logging |
| `web` | Embedded dashboard HTML, CSS and JavaScript |
| `scripts` | Standalone shell companions |
| `docs` | [API reference](docs/api.md) and [operations guide](docs/operations.md) |

## Quick start

Requires Go 1.22 or newer (standard library only — nothing to
download).

```bash
git clone https://github.com/aryangupta-au/devops-monitoring-tool.git
cd devops-monitoring-tool

# Run with the example configuration
go run ./cmd/monitor -config config.example.json

# …or build a binary
go build -o bin/monitor ./cmd/monitor
./bin/monitor -config config.example.json
```

Then open <http://localhost:8080> for the dashboard.

With no `-config` flag the monitor uses built-in defaults (port
8080, 30-second interval, health-checking its own `/api/health`).

### Docker

```bash
docker compose up --build
# Dashboard: http://localhost:8080
```

History persists on the `monitor-data` volume. See the
[operations guide](docs/operations.md) for what container metrics
do and do not represent.

## Configuration

Configuration is JSON, merged over the defaults, so a file only
needs the settings you want to change. `config.example.json`:

```json
{
  "listen_addr": ":8080",
  "collect_interval_seconds": 30,
  "history_file": "data/history.json",
  "history_max_entries": 1000,
  "disk_path": "/",
  "endpoints": [
    {
      "name": "local-dashboard",
      "url": "http://127.0.0.1:8080/api/health",
      "timeout_seconds": 3,
      "expected_status": 200
    },
    {
      "name": "example-website",
      "url": "https://example.com/",
      "timeout_seconds": 5
    }
  ],
  "alerts": {
    "cpu_percent": 90,
    "memory_percent": 90,
    "disk_percent": 85,
    "consecutive_failures": 3,
    "cooldown_seconds": 300
  }
}
```

| Setting | Meaning |
| --- | --- |
| `listen_addr` | Address for the dashboard/API, e.g. `127.0.0.1:8080` to keep it local |
| `collect_interval_seconds` | Background collection period (default 30) |
| `history_file` | Where collection records are persisted |
| `history_max_entries` | Retention cap; oldest records are pruned (default 1000) |
| `disk_path` | Filesystem to report disk usage for |
| `endpoints[].expected_status` | Status considered healthy; omit for any 2xx/3xx |
| `alerts.*_percent` | Utilisation thresholds; `0` disables a rule |
| `alerts.consecutive_failures` | Failed checks in a row before an endpoint alerts |
| `alerts.cooldown_seconds` | Quiet period after a rule fires |

Invalid configuration (duplicate endpoint names, non-HTTP URLs,
thresholds outside 0–100, …) is rejected at start-up with a clear
error rather than misbehaving later.

## API

Full reference: [docs/api.md](docs/api.md). In brief:

| Route | Description |
| --- | --- |
| `GET /` | Dashboard |
| `GET /api/health` | Liveness probe for the monitor itself |
| `GET /api/metrics` | Fresh host snapshot |
| `GET /api/endpoints` | Run health checks now |
| `GET /api/history?limit=N` | Stored collection records |
| `GET /api/alerts` | Recently fired alerts |
| `GET /api/config` | Effective configuration |
| `POST /api/collect` | Run one full collection cycle now |

```bash
curl -s http://localhost:8080/api/metrics | head -c 400
curl -s -X POST http://localhost:8080/api/collect
```

There is no authentication: bind to localhost or put the monitor
behind a reverse proxy with auth before exposing it. Details in the
[operations guide](docs/operations.md#security-notes).

## Shell scripts

```bash
# JSON snapshot of this host (waits 1s between CPU samples)
./scripts/collect.sh
./scripts/collect.sh --disk-path /var --sample-seconds 2

# Poll endpoints; exit 0 = all healthy, 1 = a failure, 2 = usage error
./scripts/healthcheck.sh https://example.com/ http://127.0.0.1:8080/api/health
./scripts/healthcheck.sh --expected 404 http://127.0.0.1:8080/nope
./scripts/healthcheck.sh --file endpoints.txt
```

Example `collect.sh` output from a Linux VM:

```json
{
  "timestamp": "2026-12-22T11:00:34Z",
  "hostname": "htch-runtime",
  "cpu": {"percent": 14.71, "cores": 4, "load1": 0.35, "load5": 0.41, "load15": 0.29},
  "memory": {"total_bytes": 8386322432, "available_bytes": 254345216, "used_bytes": 8131977216, "percent": 96.97},
  "disk": {"path": "/", "total_bytes": 8053063680, "free_bytes": 7963099136, "used_bytes": 83394560, "percent": 1.04},
  "uptime_seconds": 2238.72,
  "processes": 12
}
```

## Development

```bash
go build ./...     # compile everything
go vet ./...       # static checks
go test ./...      # unit tests for all packages
make check         # vet + test
make scripts       # smoke-test the shell scripts
```

CI (`.github/workflows/ci.yml`) runs vet, tests and a build on
every push, plus the shell-script smoke tests. Run `make fmt`
before committing Go changes.

### Verification note

This project was authored in an environment without a Go toolchain,
so the Go code was written carefully against the Go 1.22 standard
library and shipped with tests, but it was **not compiled in that
environment** — please run `go build ./...` and `go test ./...`
(or let CI do it) as the first step after cloning. The shell
scripts were executed and verified there (healthy, failing,
expected-status, file-mode and usage-error cases), the dashboard
JavaScript passed `node --check`, and the SVG assets were validated
as XML.

## Design choices and limitations

- **Standard library only.** No module downloads, no supply-chain
  surface, and the whole tool is auditable in an afternoon. The
  cost: JSON config instead of YAML, and a hand-rolled dashboard
  chart instead of a charting library.
- **JSON file history.** Deliberately simple for a single host.
  The file is rewritten atomically each cycle, which suits the
  default retention; for long-term or multi-host history, poll
  `/api/history` into a time-series database or swap
  `internal/store` behind the same interface.
- **Alerts are logged and exposed, not sent.** There is no built-in
  email/Slack/webhook sender. Poll `/api/alerts`, watch the log
  (`ALERT [critical] …`), or extend `internal/alerts`.
- **Single host.** Metrics describe the machine (or, in Docker,
  the host kernel) the monitor runs on. For fleet monitoring, run
  one per host and aggregate the APIs, or use a purpose-built
  system such as Prometheus.
- **No auth.** See the security notes in the operations guide.

## Licence

MIT — see [LICENSE](LICENSE).

Built by [Aryan Gupta](https://github.com/aryangupta-au).
