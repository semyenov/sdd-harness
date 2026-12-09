#!/bin/sh
set -eu

REPO="${CTX_GITHUB_REPO:-semyenov/sdd-harness}"
VERSION="${CTX_VERSION:-latest}"
INSTALL_DIR="${CTX_INSTALL_DIR:-$HOME/.local/bin}"
INSTALL_SERVER="${CTX_INSTALL_SERVER:-0}"

detect_os() {
  case "$(uname -s)" in
    Darwin) printf 'darwin' ;;
    Linux)  printf 'linux' ;;
    *)
      printf 'error: unsupported OS: %s\n' "$(uname -s)" >&2
      exit 1
      ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64)  printf 'amd64' ;;
    arm64|aarch64) printf 'arm64' ;;
    *)
      printf 'error: unsupported architecture: %s\n' "$(uname -m)" >&2
      exit 1
      ;;
  esac
}

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    printf 'error: sha256sum or shasum is required for checksum verification\n' >&2
    exit 1
  fi
}

download() {
  url="$1"
  dest="$2"
  if [ -n "${GITHUB_TOKEN:-}" ]; then
    curl -fsSL -H "Authorization: Bearer ${GITHUB_TOKEN}" "$url" -o "$dest"
  else
    curl -fsSL "$url" -o "$dest"
  fi
}

OS="$(detect_os)"
ARCH="$(detect_arch)"

if [ -n "${CTX_BASE_URL:-}" ]; then
  BASE_URL="${CTX_BASE_URL%/}"
elif [ "$VERSION" = "latest" ]; then
  BASE_URL="https://github.com/${REPO}/releases/latest/download"
else
  BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"
fi

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT INT TERM

CHECKSUMS_FILE="$TMP_DIR/checksums.txt"
download "${BASE_URL}/checksums.txt" "$CHECKSUMS_FILE"

install_binary() {
  asset_name="$1"
  target_name="$2"
  tmp_bin="$TMP_DIR/$asset_name"

  download "${BASE_URL}/${asset_name}" "$tmp_bin"

  expected="$(awk -v name="$asset_name" '$2 == name || $2 == "*"name {print $1; exit}' "$CHECKSUMS_FILE")"
  if [ -z "$expected" ]; then
    printf 'error: checksum entry not found for %s\n' "$asset_name" >&2
    exit 1
  fi

  actual="$(sha256_file "$tmp_bin")"
  if [ "$actual" != "$expected" ]; then
    printf 'error: SHA-256 mismatch for %s (expected %s, got %s)\n' "$asset_name" "$expected" "$actual" >&2
    exit 1
  fi

  mkdir -p "$INSTALL_DIR"
  chmod +x "$tmp_bin"
  mv "$tmp_bin" "${INSTALL_DIR}/${target_name}"
  printf 'Installed %s -> %s/%s\n' "$asset_name" "$INSTALL_DIR" "$target_name"
}

install_binary "ctx-${OS}-${ARCH}" "ctx"

if [ "$INSTALL_SERVER" = "1" ]; then
  install_binary "ctx-serve-${OS}-${ARCH}" "ctx-serve"
fi

case ":${PATH:-}:" in
  *":${INSTALL_DIR}:"*) ;;
  *)
    printf '\nAdd %s to your PATH:\n  export PATH="%s:$PATH"\n' "$INSTALL_DIR" "$INSTALL_DIR"
    ;;
esac
