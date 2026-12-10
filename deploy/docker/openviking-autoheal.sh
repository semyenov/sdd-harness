#!/bin/sh
set -eu

# Pass through healthcheck or non-server invocations directly.
case "${1:-}" in
  --healthcheck|--help|-h)
    exec openviking-entrypoint "$@"
    ;;
esac

# Clean any stale lock left by a previous SIGKILL before first attempt.
rm -f /app/.openviking/.openviking.lock /app/.openviking/data/.openviking.lock

status=0
openviking-entrypoint "$@" || status=$?
if [ "${status}" -eq 0 ]; then
  exit 0
fi

echo "[openviking-autoheal] openviking-entrypoint exited with code ${status}; resetting rebuildable vectordb index and retrying once..." >&2
rm -rf /app/.openviking/data/vectordb /app/.openviking/vectordb /app/.openviking/data/.openviking.lock /app/.openviking/.openviking.lock
exec openviking-entrypoint "$@"
