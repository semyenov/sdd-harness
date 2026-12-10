#!/bin/sh
set -eu

# Pass through healthcheck or non-server invocations directly.
case "${1:-}" in
  --healthcheck|--help|-h)
    exec openviking-entrypoint "$@"
    ;;
esac

# Clean any stale lock left by a previous SIGKILL before first attempt.
rm -f /app/.openviking/.openviking.lock

if openviking-entrypoint "$@"; then
  exit 0
fi

status=$?
echo "[openviking-autoheal] openviking-entrypoint exited with code ${status}; resetting rebuildable vectordb index and retrying once..." >&2
rm -rf /app/.openviking/vectordb /app/.openviking/.openviking.lock
exec openviking-entrypoint "$@"
