# REST API reference

Base URL: wherever the monitor listens, `http://localhost:8080` by
default. All API responses are JSON. There is no authentication —
run the monitor on a trusted network or behind a reverse proxy that
adds it (see [operations.md](operations.md)).

## `GET /api/health`

Liveness probe for the monitor process itself. Point your load
balancer, Docker `HEALTHCHECK` or uptime service here.

```json
{
  "status": "ok",
  "started_at": "2026-12-22T10:00:00Z",
  "uptime_seconds": 3723.4,
  "history_records": 124
}
```

## `GET /api/metrics`

Collects and returns a fresh host snapshot. Note that CPU
utilisation is the delta since the previous collection, so the very
first call after start-up reports `0`.

```json
{
  "timestamp": "2026-12-22T11:02:00Z",
  "hostname": "web-server-01",
  "os": "linux",
  "arch": "amd64",
  "go_version": "go1.22.0",
  "goroutines": 12,
  "uptime_seconds": 1058400.5,
  "processes": 214,
  "cpu": {
    "percent": 23.4, "cores": 8,
    "load1": 0.52, "load5": 0.58, "load15": 0.59
  },
  "memory": {
    "total_bytes": 17179869184,
    "available_bytes": 6657199309,
    "used_bytes": 10522669875,
    "percent": 61.2
  },
  "disk": {
    "path": "/",
    "total_bytes": 214748364800,
    "free_bytes": 120259084288,
    "used_bytes": 94489280512,
    "percent": 44.0
  }
}
```

Field notes:

- `memory.used_bytes` is `total - available`, where *available* is
  the kernel's `MemAvailable` estimate (free memory plus reclaimable
  cache). It will not match `free`'s "used" column exactly, and that
  is intentional: it reflects memory pressure better.
- `disk.free_bytes` is space available to unprivileged users
  (`Bavail`), excluding the root-reserved blocks.
- On non-Linux hosts the `/proc`-backed fields are zero; runtime
  fields (cores, goroutines, Go version) are still reported.

## `GET /api/endpoints`

Runs the configured health checks immediately and returns the
results in configuration order.

```json
{
  "results": [
    {
      "name": "website",
      "url": "https://example.com/",
      "healthy": true,
      "status_code": 200,
      "latency_ms": 42.1,
      "checked_at": "2026-12-22T11:02:00Z"
    }
  ]
}
```

`status_code` is `0` when no response was received; `error` then
explains why (timeout, connection refused, DNS failure, …).

## `GET /api/history?limit=N`

Returns stored collection records, oldest first. `limit` defaults to
100; `limit=0` returns everything retained. Each record bundles the
snapshot, the health results and any alerts from one cycle:

```json
{
  "records": [
    {
      "timestamp": "2026-12-22T11:02:00Z",
      "snapshot": { "...": "as /api/metrics" },
      "health": [ { "...": "as /api/endpoints entries" } ],
      "alerts": []
    }
  ]
}
```

A non-integer or negative `limit` returns `400`.

## `GET /api/alerts`

Alerts fired across the most recent 200 records, capped at the
latest 50, oldest first. Always a JSON array (never `null`).

```json
{
  "alerts": [
    {
      "rule": "disk_threshold",
      "severity": "warning",
      "message": "Disk utilisation 87.3% is at or above the 85.0% threshold",
      "value": 87.3,
      "fired_at": "2026-12-22T11:02:00Z"
    }
  ]
}
```

Rules: `cpu_threshold`, `memory_threshold`, `disk_threshold`, and
`endpoint_down:<name>` for consecutive health-check failures.
Severity is `warning`, escalating to `critical` at 95% utilisation
or for a down endpoint.

## `GET /api/config`

The effective configuration after defaults are merged. The config
contains no secrets, so it is safe to expose on a trusted network —
and handy for confirming what the process actually loaded.

## `POST /api/collect`

Runs one full cycle now (collect → check → evaluate → persist) and
returns the stored record. The dashboard's **Collect now** button
uses this. Other methods on any route return `405`.

## Dashboard routes

| Route         | Content                    |
| ------------- | -------------------------- |
| `GET /`       | Dashboard HTML             |
| `GET /styles.css` | Dashboard stylesheet   |
| `GET /app.js` | Dashboard script           |

Assets are embedded in the binary with `go:embed`; there are no
static files to deploy alongside it.
