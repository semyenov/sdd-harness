#!/usr/bin/env bash
set -euo pipefail

/usr/local/bin/harnessd &
HARNESS_PID=$!

trap 'kill "$HARNESS_PID" 2>/dev/null || true' EXIT INT TERM

for _ in $(seq 1 40); do
  if [ -S "${SDD_HARNESS_SOCK:-/run/harness/harnessd.sock}" ]; then
    break
  fi
  sleep 0.1
done

if [ "$#" -gt 0 ]; then
  exec "$@"
fi

exec tail -f /dev/null
