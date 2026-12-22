# Operations guide

How to run the monitor day to day, and the trade-offs behind its
design.

## Running as a systemd service

Build the binary, copy it plus a config to the host, then:

```ini
# /etc/systemd/system/devops-monitor.service
[Unit]
Description=DevOps Monitoring Tool
After=network-online.target
Wants=network-online.target

[Service]
User=monitor
WorkingDirectory=/opt/devops-monitoring-tool
ExecStart=/opt/devops-monitoring-tool/monitor -config /opt/devops-monitoring-tool/config.json
Restart=on-failure
RestartSec=5
# The monitor only reads /proc and writes its history file.
ProtectSystem=strict
ReadWritePaths=/opt/devops-monitoring-tool/data
PrivateTmp=true
NoNewPrivileges=true

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now devops-monitor
journalctl -u devops-monitor -f   # alerts are logged as ALERT [severity] ...
```

The process handles `SIGINT`/`SIGTERM` with a graceful HTTP
shutdown (10-second grace period), so `systemctl stop` and
`docker stop` are clean.

## Running in Docker

`docker compose up --build` starts the monitor with history on a
named volume. Two things to know about container metrics:

- `/proc` inside a container reflects the **host** kernel, so CPU,
  memory, load and uptime describe the host, not the container's
  cgroup limits.
- Disk figures describe the filesystem at `disk_path` inside the
  container. To watch the host's root filesystem, mount it read-only
  (for example `- /:/host:ro`) and set `"disk_path": "/host"`.

The image runs as a non-root user and defines a `HEALTHCHECK`
against `/api/health`.

## Tuning collection and retention

- `collect_interval_seconds` — 30s is a good default. Shorter
  intervals make CPU percentages noisier (small delta window) and
  grow the history file faster.
- `history_max_entries` — the JSON history is rewritten in full on
  each cycle (atomically, via a temp file and rename). At the
  default 1,000 entries and 30s interval that is roughly 8 hours of
  history and a file of a few megabytes. Raising it to 100,000
  makes each rewrite noticeably heavier; if you need long retention,
  ship the records to a real time-series database instead (poll
  `/api/history`, or replace `internal/store`).

## Alert tuning

- Thresholds at 90/90/85 (CPU/memory/disk) suit a typical small
  server. Memory percentage uses `MemAvailable`, so a host using
  page cache aggressively will not false-alert.
- `consecutive_failures: 3` with a 30s interval means an endpoint
  must be down for roughly 60–90 seconds before alerting — long
  enough to ride out a restart, short enough to matter.
- `cooldown_seconds: 300` caps each rule to one alert per five
  minutes while the problem persists. Alerts appear in the log, the
  dashboard and `/api/alerts`; there is deliberately no email/Slack
  sender built in. Wire one up by polling `/api/alerts`, or extend
  `internal/alerts` with a notifier interface.

## Security notes

- The API and dashboard have **no authentication**. Bind to
  localhost (`"listen_addr": "127.0.0.1:8080"`) and reach it over
  SSH, or put it behind a reverse proxy with auth/TLS (Caddy,
  nginx, Tailscale, …) before exposing it.
- `POST /api/collect` is the only state-changing route; it can only
  trigger a collection cycle, but it is still worth keeping off the
  public internet.
- Endpoint URLs in the config are fetched server-side. Only put
  URLs you trust in the config — the same caution as any SSRF
  surface applies if untrusted users can edit it.

## Troubleshooting

| Symptom | Likely cause |
| --- | --- |
| CPU always `0%` | First sample after start-up (expected once), or `/proc/stat` unreadable (non-Linux host). |
| Memory/disk show `0` | Non-Linux host, or `disk_path` does not exist. |
| Endpoint always unhealthy | Check `error` in `/api/endpoints`; common causes are TLS errors, wrong `expected_status`, or the target blocking the `devops-monitoring-tool` user agent. |
| History not persisting | `history_file` directory not writable by the service user; the error is logged each cycle. |
| Corrupt history error at start-up | The JSON file was edited or truncated. The monitor refuses to silently discard it — fix or move the file aside and restart. |

## Shell scripts without the binary

`scripts/collect.sh` prints the same style of JSON snapshot using
only bash, awk and df — useful in cron or rescue shells.
`scripts/healthcheck.sh` polls URLs and exits non-zero on failure,
which drops straight into CI smoke tests:

```bash
./scripts/healthcheck.sh --timeout 10 https://example.com/health
```
