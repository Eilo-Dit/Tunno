#!/bin/sh
set -e

REPO="${TUNNO_REPO:-EiloPike/Tunno}"
INSTALL_DIR="${TUNNO_INSTALL_DIR:-/usr/local/bin}"
APP_DIR="/Applications"
APP_PATH="${APP_DIR}/Tunno.app"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *) echo "Unsupported architecture: $ARCH" >&2; exit 1 ;;
esac

case "$OS" in
  darwin|linux) ;;
  *) echo "Unsupported OS: $OS (use install.ps1 on Windows)" >&2; exit 1 ;;
esac

resolve_latest_version() {
  ver="$(curl -fsSL --retry 2 --retry-delay 1 "https://api.github.com/repos/${REPO}/releases/latest" 2>/dev/null \
    | grep '"tag_name":' \
    | head -n 1 \
    | sed -E 's/.*"v?([^"]+)".*/\1/' || true)"
  if [ -n "$ver" ]; then
    printf '%s\n' "$ver"
    return 0
  fi

  # Fallback: follow /releases/latest redirect (avoids GitHub API rate limits on shared IPs)
  final_url="$(curl -fsSLI --retry 2 --retry-delay 1 -o /dev/null -w '%{url_effective}' "https://github.com/${REPO}/releases/latest" 2>/dev/null || true)"
  ver="$(printf '%s\n' "$final_url" | sed -nE 's#.*/releases/tag/v?([^/?#]+).*#\1#p' | head -n 1)"
  if [ -n "$ver" ]; then
    printf '%s\n' "$ver"
    return 0
  fi
  return 1
}

if [ -n "${TUNNO_VERSION:-}" ]; then
  VERSION="${TUNNO_VERSION#v}"
else
  VERSION="$(resolve_latest_version || true)"
fi

if [ -z "$VERSION" ]; then
  echo "Failed to determine latest version from GitHub releases (${REPO})." >&2
  exit 1
fi

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

ensure_dir() {
  dir="$1"
  if [ ! -d "$dir" ]; then
    mkdir -p "$dir" 2>/dev/null || sudo mkdir -p "$dir"
  fi
}

download_file() {
  url="$1"
  dest="$2"
  if [ -t 2 ]; then
    curl -fL --retry 3 --retry-delay 1 --progress-bar "$url" -o "$dest"
  else
    curl -fsSL --retry 3 --retry-delay 1 "$url" -o "$dest"
  fi
}

restart_running_daemon() {
  bin_path="$1"
  if [ -x "$bin_path" ] && "$bin_path" daemon status --json 2>/dev/null | grep -q '"running":[[:space:]]*true'; then
    echo "Restarting running Tunno daemon..."
    "$bin_path" daemon restart >/dev/null 2>&1 || "$bin_path" daemon stop >/dev/null 2>&1 || true
  fi
}

echo "Installing Tunno v${VERSION} for ${OS}/${ARCH}..."

ensure_dir "$INSTALL_DIR"

if [ "$OS" = "darwin" ]; then
  URL="https://github.com/${REPO}/releases/download/v${VERSION}/Tunno-v${VERSION}-macOS-universal.zip"
  ZIP_FILE="${TMP_DIR}/Tunno.zip"

  echo "Downloading ${URL}..."
  download_file "$URL" "$ZIP_FILE"

  if command -v ditto >/dev/null 2>&1; then
    ditto -x -k "$ZIP_FILE" "$TMP_DIR"
  else
    unzip -q "$ZIP_FILE" -d "$TMP_DIR"
  fi

  if [ ! -d "${TMP_DIR}/Tunno.app" ]; then
    echo "Extracted archive does not contain Tunno.app." >&2
    exit 1
  fi

  if [ -w "$APP_DIR" ] && { [ ! -e "$APP_PATH" ] || [ -w "$APP_PATH" ]; }; then
    rm -rf "$APP_PATH"
    mv "${TMP_DIR}/Tunno.app" "$APP_PATH"
    xattr -cr "$APP_PATH" 2>/dev/null || true
  else
    echo "Requesting sudo to install Tunno.app into ${APP_DIR}..."
    sudo rm -rf "$APP_PATH"
    sudo mv "${TMP_DIR}/Tunno.app" "$APP_PATH"
    sudo xattr -cr "$APP_PATH" 2>/dev/null || true
  fi

  APP_BIN="${APP_PATH}/Contents/MacOS/Tunno"
  if [ -w "$INSTALL_DIR" ]; then
    ln -sf "$APP_BIN" "${INSTALL_DIR}/tunno"
    ln -sf "$APP_BIN" "${INSTALL_DIR}/tun"
  else
    echo "Requesting sudo to link CLI into ${INSTALL_DIR}..."
    sudo ln -sf "$APP_BIN" "${INSTALL_DIR}/tunno"
    sudo ln -sf "$APP_BIN" "${INSTALL_DIR}/tun"
  fi

  restart_running_daemon "${INSTALL_DIR}/tun"

  echo ""
  echo "Tunno v${VERSION} installed!"
  echo "  App : ${APP_PATH}"
  echo "  CLI : ${INSTALL_DIR}/tunno (alias: ${INSTALL_DIR}/tun)"
  echo ""
  echo "Quick start:"
  echo "  - Open Tunno from /Applications or Spotlight"
  echo "  - Or run: tun ui"
else
  URL="https://github.com/${REPO}/releases/download/v${VERSION}/tunno_${VERSION}_linux_${ARCH}.tar.gz"
  TAR_FILE="${TMP_DIR}/tunno.tar.gz"

  echo "Downloading ${URL}..."
  download_file "$URL" "$TAR_FILE"
  tar -xzf "$TAR_FILE" -C "$TMP_DIR"

  if [ ! -f "${TMP_DIR}/tunno" ]; then
    echo "Extracted archive does not contain tunno binary." >&2
    exit 1
  fi

  chmod 755 "${TMP_DIR}/tunno"
  if [ -w "$INSTALL_DIR" ]; then
    mv "${TMP_DIR}/tunno" "${INSTALL_DIR}/tunno"
    ln -sf "${INSTALL_DIR}/tunno" "${INSTALL_DIR}/tun"
  else
    echo "Requesting sudo to install into ${INSTALL_DIR}..."
    sudo mv "${TMP_DIR}/tunno" "${INSTALL_DIR}/tunno"
    sudo ln -sf "${INSTALL_DIR}/tunno" "${INSTALL_DIR}/tun"
  fi

  restart_running_daemon "${INSTALL_DIR}/tun"

  echo ""
  echo "Tunno v${VERSION} installed to ${INSTALL_DIR}/tunno (alias: tun)"
  echo "Run 'tun ui' to launch Tunno!"
fi
