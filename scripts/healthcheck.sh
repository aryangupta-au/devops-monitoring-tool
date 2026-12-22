#!/usr/bin/env bash
# healthcheck.sh — poll HTTP endpoints from the shell.
#
# Handy for cron, CI smoke tests and quick manual checks without
# running the full monitor. Uses curl when available, wget otherwise.
#
# Usage:
#   scripts/healthcheck.sh [--timeout SECONDS] [--expected CODE] URL [URL...]
#   scripts/healthcheck.sh --file endpoints.txt
#
# The endpoints file holds one URL per line; blank lines and lines
# starting with # are ignored.
#
# Exit status: 0 when every endpoint is healthy, 1 when any check
# fails, 2 for usage errors. A check is healthy when the HTTP status
# equals --expected (default: any 2xx or 3xx).
set -u

TIMEOUT=5
EXPECTED=""
FILE=""
URLS=()

usage() {
  cat <<'EOF'
Usage: healthcheck.sh [--timeout SECONDS] [--expected CODE] URL [URL...]
       healthcheck.sh [--timeout SECONDS] [--expected CODE] --file FILE

Options:
  --timeout SECONDS   per-request timeout (default: 5)
  --expected CODE     HTTP status considered healthy (default: any 2xx/3xx)
  --file FILE         read URLs from FILE, one per line (# comments allowed)
  -h, --help          show this help

Exit status: 0 = all healthy, 1 = a check failed, 2 = usage error.
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --timeout)
      [ $# -ge 2 ] || { echo "healthcheck.sh: --timeout needs a value" >&2; exit 2; }
      TIMEOUT="$2"; shift 2 ;;
    --expected)
      [ $# -ge 2 ] || { echo "healthcheck.sh: --expected needs a value" >&2; exit 2; }
      EXPECTED="$2"; shift 2 ;;
    --file)
      [ $# -ge 2 ] || { echo "healthcheck.sh: --file needs a value" >&2; exit 2; }
      FILE="$2"; shift 2 ;;
    -h|--help)
      usage; exit 0 ;;
    --*)
      echo "healthcheck.sh: unknown option: $1" >&2; usage >&2; exit 2 ;;
    *)
      URLS+=("$1"); shift ;;
  esac
done

case "$TIMEOUT" in
  ''|*[!0-9]*)
    echo "healthcheck.sh: --timeout must be a whole number of seconds" >&2; exit 2 ;;
esac
if [ -n "$EXPECTED" ]; then
  case "$EXPECTED" in
    [0-9][0-9][0-9]) ;;
    *) echo "healthcheck.sh: --expected must be a three-digit HTTP status" >&2; exit 2 ;;
  esac
fi

if [ -n "$FILE" ]; then
  if [ ! -r "$FILE" ]; then
    echo "healthcheck.sh: cannot read file: $FILE" >&2; exit 2
  fi
  while IFS= read -r line || [ -n "$line" ]; do
    # Trim surrounding whitespace, skip blanks and comments.
    line="${line#"${line%%[![:space:]]*}"}"
    line="${line%"${line##*[![:space:]]}"}"
    case "$line" in
      ''|'#'*) continue ;;
    esac
    URLS+=("$line")
  done < "$FILE"
fi

if [ "${#URLS[@]}" -eq 0 ]; then
  echo "healthcheck.sh: no URLs given" >&2; usage >&2; exit 2
fi

if command -v curl >/dev/null 2>&1; then
  CLIENT="curl"
elif command -v wget >/dev/null 2>&1; then
  CLIENT="wget"
else
  echo "healthcheck.sh: neither curl nor wget is installed" >&2
  exit 2
fi

is_healthy() {
  local code="$1"
  if [ -n "$EXPECTED" ]; then
    [ "$code" = "$EXPECTED" ]
  else
    [ "$code" -ge 200 ] && [ "$code" -lt 400 ]
  fi
}

check_curl() {
  # Prints "CODE LATENCY_MS"; CODE is 000 when no response arrived.
  local url="$1" output code seconds
  output="$(curl -s -o /dev/null --max-time "$TIMEOUT" \
    -A "devops-monitoring-tool/healthcheck" \
    -w '%{http_code} %{time_total}' "$url" 2>/dev/null)"
  code="${output%% *}"
  seconds="${output##* }"
  case "$code" in ''|*[!0-9]*) code="000" ;; esac
  case "$seconds" in ''|*[!0-9.]*) seconds="0" ;; esac
  awk -v code="$code" -v seconds="$seconds" \
    'BEGIN { printf "%s %.1f", code, seconds * 1000 }'
}

check_wget() {
  # wget cannot easily report the status code, so healthy means the
  # request succeeded; the code is reported as 200/000 accordingly.
  local url="$1" start end
  start="$(date +%s%N 2>/dev/null || date +%s)"
  if wget -q --spider --timeout="$TIMEOUT" --tries=1 \
      --user-agent="devops-monitoring-tool/healthcheck" "$url" 2>/dev/null; then
    end="$(date +%s%N 2>/dev/null || date +%s)"
    awk -v start="$start" -v end="$end" \
      'BEGIN { printf "200 %.1f", (end - start) / 1000000 }'
  else
    end="$(date +%s%N 2>/dev/null || date +%s)"
    awk -v start="$start" -v end="$end" \
      'BEGIN { printf "000 %.1f", (end - start) / 1000000 }'
  fi
}

FAILURES=0
for url in "${URLS[@]}"; do
  if [ "$CLIENT" = "curl" ]; then
    read -r code latency_ms <<EOF
$(check_curl "$url")
EOF
  else
    read -r code latency_ms <<EOF
$(check_wget "$url")
EOF
  fi

  if is_healthy "$code"; then
    printf 'OK   %s  HTTP %s  %s ms\n' "$url" "$code" "$latency_ms"
  else
    printf 'FAIL %s  HTTP %s  %s ms\n' "$url" "$code" "$latency_ms"
    FAILURES=$((FAILURES + 1))
  fi
done

TOTAL="${#URLS[@]}"
PASSED=$((TOTAL - FAILURES))
printf '%d/%d endpoints healthy\n' "$PASSED" "$TOTAL"

if [ "$FAILURES" -gt 0 ]; then
  exit 1
fi
exit 0
