#!/usr/bin/env bash
set -euo pipefail

# Безопасный запуск локального harnessd (в том числе из macOS LaunchAgent)
# без хранения токенов в plist-файле или Git.

SCRIPT_PATH="${BASH_SOURCE[0]}"
while [ -L "$SCRIPT_PATH" ]; do
  LINK_DIR="$(cd -P "$(dirname "$SCRIPT_PATH")" && pwd)"
  SCRIPT_PATH="$(readlink "$SCRIPT_PATH")"
  [[ "$SCRIPT_PATH" != /* ]] && SCRIPT_PATH="$LINK_DIR/$SCRIPT_PATH"
done
REPO_ROOT="$(cd -P "$(dirname "$SCRIPT_PATH")/.." && pwd)"

ENV_FILE="${SDD_ENV_FILE:-$REPO_ROOT/deploy/docker/.env}"
if [ -z "${CONTROL_PLANE_TOKEN:-}" ] && [ -f "$ENV_FILE" ]; then
  val="$(awk -F= '/^(AGENT_CONTROL_PLANE_TOKEN|CONTROL_PLANE_TOKEN)=/{v=substr($0, index($0, "=")+1)} END{print v}' "$ENV_FILE" | tr -d '\r' | sed -e 's/^"//' -e 's/"$//' -e "s/^'//" -e "s/'$//")"
  if [ -n "$val" ]; then
    CONTROL_PLANE_TOKEN="$val"
  fi
fi

for dir in /opt/homebrew/bin /usr/local/go/bin /usr/local/bin "$HOME/go/bin" "$HOME/.local/bin"; do
  if [ -d "$dir" ] && [[ ":${PATH:-}:" != *":$dir:"* ]]; then
    PATH="$dir${PATH:+:$PATH}"
  fi
done
export PATH

export SDD_HARNESS_SOCK="${SDD_HARNESS_SOCK:-/tmp/sdd-harnessd.sock}"
export SDD_HARNESS_STATE_DIR="${SDD_HARNESS_STATE_DIR:-$(dirname "$SDD_HARNESS_SOCK")}"
export CONTROL_PLANE_URL="${CONTROL_PLANE_URL:-http://127.0.0.1:8799}"
export CONTROL_PLANE_TOKEN="${CONTROL_PLANE_TOKEN:-sdd-admin-change-me}"
export SDD_ACTOR_ID="${SDD_ACTOR_ID:-dev}"

HARNESSD_BIN="${SDD_HARNESSD_BIN:-$REPO_ROOT/bin/harnessd}"
if [ ! -x "$HARNESSD_BIN" ]; then
  HARNESSD_BIN="$(command -v harnessd)"
fi

exec "$HARNESSD_BIN"
