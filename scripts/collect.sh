#!/usr/bin/env bash
# collect.sh — print one JSON snapshot of host metrics.
#
# A dependency-light companion to the Go collector: it reads /proc
# directly and uses df for disk usage, so it works on minimal Linux
# hosts (cron jobs, rescue shells, containers without the binary).
#
# Usage:
#   scripts/collect.sh [--disk-path PATH] [--sample-seconds N]
#
# CPU utilisation needs two /proc/stat samples, so the script waits
# --sample-seconds (default 1) between reads. Output is a single
# JSON object on stdout; diagnostics go to stderr.
set -u

DISK_PATH="/"
SAMPLE_SECONDS=1

usage() {
  cat <<'EOF'
Usage: collect.sh [--disk-path PATH] [--sample-seconds N]

Print a JSON snapshot of CPU, memory, disk, load and uptime.

Options:
  --disk-path PATH      filesystem to report (default: /)
  --sample-seconds N    gap between CPU samples (default: 1)
  -h, --help            show this help
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --disk-path)
      [ $# -ge 2 ] || { echo "collect.sh: --disk-path needs a value" >&2; exit 2; }
      DISK_PATH="$2"; shift 2 ;;
    --sample-seconds)
      [ $# -ge 2 ] || { echo "collect.sh: --sample-seconds needs a value" >&2; exit 2; }
      SAMPLE_SECONDS="$2"; shift 2 ;;
    -h|--help)
      usage; exit 0 ;;
    *)
      echo "collect.sh: unknown argument: $1" >&2; usage >&2; exit 2 ;;
  esac
done

case "$SAMPLE_SECONDS" in
  ''|*[!0-9.]*)
    echo "collect.sh: --sample-seconds must be a number" >&2; exit 2 ;;
esac

if [ ! -r /proc/stat ] || [ ! -r /proc/meminfo ]; then
  echo "collect.sh: /proc is not available; this script needs Linux" >&2
  exit 1
fi

# --- CPU: two samples of the aggregate /proc/stat line -------------
read_cpu() {
  awk '/^cpu /{print $2, $3, $4, $5, $6, $7, $8, $9; exit}' /proc/stat
}

CPU_FIRST="$(read_cpu)"
sleep "$SAMPLE_SECONDS"
CPU_SECOND="$(read_cpu)"

CPU_PERCENT="$(awk -v first="$CPU_FIRST" -v second="$CPU_SECOND" 'BEGIN {
  n1 = split(first, a, " "); n2 = split(second, b, " ");
  total1 = busy1 = total2 = busy2 = 0;
  for (i = 1; i <= n1; i++) total1 += a[i];
  for (i = 1; i <= n2; i++) total2 += b[i];
  busy1 = total1 - a[4] - a[5];   # minus idle and iowait
  busy2 = total2 - b[4] - b[5];
  delta = total2 - total1;
  if (delta <= 0) { print "0.00"; exit }
  printf "%.2f", (busy2 - busy1) / delta * 100;
}')"

CORES="$(awk '/^cpu[0-9]+/{count++} END{print count + 0}' /proc/stat)"

# --- Memory, load, uptime -------------------------------------------
read -r MEM_TOTAL_KB MEM_AVAILABLE_KB <<EOF
$(awk '/^MemTotal:/{total=$2} /^MemAvailable:/{avail=$2} END{print total + 0, avail + 0}' /proc/meminfo)
EOF

read -r LOAD1 LOAD5 LOAD15 <<EOF
$(awk '{print $1, $2, $3}' /proc/loadavg)
EOF

UPTIME_SECONDS="$(awk '{printf "%.2f", $1}' /proc/uptime)"
PROCESSES="$(find /proc -maxdepth 1 -type d -name '[0-9]*' 2>/dev/null | wc -l | tr -d ' ')"

# --- Disk -------------------------------------------------------------
# df -P -k: POSIX output, 1K blocks. Fields: filesystem, blocks,
# used, available, capacity, mount point.
read -r DISK_TOTAL_KB DISK_USED_KB DISK_FREE_KB <<EOF
$(df -P -k "$DISK_PATH" 2>/dev/null | awk 'NR==2{print $2, $3, $4}')
EOF
if [ -z "${DISK_TOTAL_KB:-}" ]; then
  echo "collect.sh: could not stat disk path: $DISK_PATH" >&2
  exit 1
fi

HOSTNAME_VALUE="$(hostname 2>/dev/null || echo unknown)"
TIMESTAMP="$(date -u '+%Y-%m-%dT%H:%M:%SZ')"

awk \
  -v timestamp="$TIMESTAMP" \
  -v hostname="$HOSTNAME_VALUE" \
  -v cpu_percent="$CPU_PERCENT" \
  -v cores="$CORES" \
  -v load1="$LOAD1" -v load5="$LOAD5" -v load15="$LOAD15" \
  -v mem_total_kb="$MEM_TOTAL_KB" -v mem_avail_kb="$MEM_AVAILABLE_KB" \
  -v disk_path="$DISK_PATH" \
  -v disk_total_kb="$DISK_TOTAL_KB" -v disk_used_kb="$DISK_USED_KB" -v disk_free_kb="$DISK_FREE_KB" \
  -v uptime="$UPTIME_SECONDS" \
  -v processes="$PROCESSES" \
  'BEGIN {
    mem_total = mem_total_kb * 1024;
    mem_avail = mem_avail_kb * 1024;
    mem_used  = mem_total - mem_avail;
    mem_pct   = mem_total > 0 ? mem_used / mem_total * 100 : 0;
    disk_total = disk_total_kb * 1024;
    disk_used  = disk_used_kb * 1024;
    disk_free  = disk_free_kb * 1024;
    disk_pct   = disk_total > 0 ? disk_used / disk_total * 100 : 0;
    printf "{\n";
    printf "  \"timestamp\": \"%s\",\n", timestamp;
    printf "  \"hostname\": \"%s\",\n", hostname;
    printf "  \"cpu\": {\"percent\": %.2f, \"cores\": %d, \"load1\": %.2f, \"load5\": %.2f, \"load15\": %.2f},\n", cpu_percent, cores, load1, load5, load15;
    printf "  \"memory\": {\"total_bytes\": %d, \"available_bytes\": %d, \"used_bytes\": %d, \"percent\": %.2f},\n", mem_total, mem_avail, mem_used, mem_pct;
    printf "  \"disk\": {\"path\": \"%s\", \"total_bytes\": %d, \"free_bytes\": %d, \"used_bytes\": %d, \"percent\": %.2f},\n", disk_path, disk_total, disk_free, disk_used, disk_pct;
    printf "  \"uptime_seconds\": %.2f,\n", uptime;
    printf "  \"processes\": %d\n", processes;
    printf "}\n";
  }'
