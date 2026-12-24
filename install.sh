#!/usr/bin/env bash
set -euo pipefail

REPO="Dejveko/byok-keychain"
APP_NAME="BYOK Keychain"
BIN_NAME="byok-keychain"
ASSET_NAME="byok-keychain-linux-x64"
ICON_URL="https://raw.githubusercontent.com/${REPO}/main/assets/icon.png"

SCRIPT_PATH=""
if [ -n "${BASH_SOURCE[0]:-}" ] && [ -f "${BASH_SOURCE[0]}" ]; then
  SCRIPT_PATH="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/$(basename "${BASH_SOURCE[0]}")"
fi

TMP_DIR="$(mktemp -d)"
cleanup() {
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT

ask() {
  local prompt="$1"
  local default="${2:-}"
  local reply=""
  if [ -r /dev/tty ]; then
    read -r -p "$prompt" reply < /dev/tty || true
  else
    read -r -p "$prompt" reply || true
  fi
  if [ -z "$reply" ]; then
    printf '%s' "$default"
  else
    printf '%s' "$reply"
  fi
}

echo "=========================================="
echo "  ${APP_NAME} — Linux Setup Wizard"
echo "=========================================="
echo

# 1. Check & install runtime dependencies
echo "[1/4] Checking runtime dependencies..."
MISSING_PKGS=()

if ! command -v curl >/dev/null 2>&1; then
  MISSING_PKGS+=("curl")
fi

if command -v dpkg >/dev/null 2>&1; then
  if ! dpkg -s libgtk-3-0 >/dev/null 2>&1 && ! dpkg -s libgtk-3-0t64 >/dev/null 2>&1; then
    MISSING_PKGS+=("libgtk-3-0")
  fi
  if ! dpkg -s libwebkit2gtk-4.1-0 >/dev/null 2>&1 && ! dpkg -s libwebkit2gtk-4.0-37 >/dev/null 2>&1; then
    if apt-cache show libwebkit2gtk-4.1-0 >/dev/null 2>&1; then
      MISSING_PKGS+=("libwebkit2gtk-4.1-0")
    else
      MISSING_PKGS+=("libwebkit2gtk-4.0-37")
    fi
  fi
fi

if [ ${#MISSING_PKGS[@]} -gt 0 ]; then
  echo "Installing missing packages: ${MISSING_PKGS[*]}"
  sudo apt-get update -qq
  sudo apt-get install -y "${MISSING_PKGS[@]}"
else
  echo "All runtime dependencies are already installed."
fi
echo

# 2. Ask installation options
DEFAULT_DIR="$HOME/.local/bin"
INSTALL_DIR="$(ask "Install directory [${DEFAULT_DIR}]: " "$DEFAULT_DIR")"
INSTALL_DIR="${INSTALL_DIR/#\~/$HOME}"

SHORTCUT_ANS="$(ask "Create a Desktop shortcut? [Y/n]: " "Y")"
CREATE_SHORTCUT=true
case "$SHORTCUT_ANS" in
  [nN]|[nN][oO]) CREATE_SHORTCUT=false ;;
esac

echo

# 3. Resolve latest release asset and download
echo "[2/4] Finding latest release on GitHub (${REPO})..."
DOWNLOAD_URL=""
RELEASE_JSON="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" 2>/dev/null || true)"
if [ -n "$RELEASE_JSON" ]; then
  DOWNLOAD_URL="$(printf '%s' "$RELEASE_JSON" | grep -oE "https://[^\"]+/${ASSET_NAME}" | head -n 1 || true)"
fi

if [ -z "$DOWNLOAD_URL" ]; then
  DOWNLOAD_URL="https://github.com/${REPO}/releases/latest/download/${ASSET_NAME}"
fi

echo "[3/4] Downloading ${ASSET_NAME}..."
BIN_TMP="${TMP_DIR}/${BIN_NAME}"
if ! curl -fL --progress-bar "$DOWNLOAD_URL" -o "$BIN_TMP"; then
  echo
  echo "Error: Could not download ${ASSET_NAME} from:"
  echo "  ${DOWNLOAD_URL}"
  echo "Make sure a GitHub Release with Linux assets is published, or build from source."
  exit 1
fi

chmod +x "$BIN_TMP"

# 4. Install binary, icon, menu entry, and optional Desktop shortcut
echo "[4/4] Installing to ${INSTALL_DIR}..."
TARGET_BIN="${INSTALL_DIR%/}/${BIN_NAME}"
if mkdir -p "$INSTALL_DIR" 2>/dev/null && [ -w "$INSTALL_DIR" ]; then
  cp "$BIN_TMP" "$TARGET_BIN"
  chmod 0755 "$TARGET_BIN"
else
  sudo mkdir -p "$INSTALL_DIR"
  sudo cp "$BIN_TMP" "$TARGET_BIN"
  sudo chmod 0755 "$TARGET_BIN"
fi

ICON_DIR="$HOME/.local/share/icons/hicolor/256x256/apps"
APP_DIR="$HOME/.local/share/applications"
mkdir -p "$ICON_DIR" "$APP_DIR"
curl -fsSL "$ICON_URL" -o "${ICON_DIR}/${BIN_NAME}.png" 2>/dev/null || true

DESKTOP_CONTENT="[Desktop Entry]
Name=${APP_NAME}
Comment=Lightweight desktop chat client for DeepSeek and OpenAI-compatible BYOK APIs
Exec=${TARGET_BIN}
Icon=${BIN_NAME}
Terminal=false
Type=Application
Categories=Utility;Development;
StartupNotify=true
"

printf '%s' "$DESKTOP_CONTENT" > "${APP_DIR}/${BIN_NAME}.desktop"
chmod 0644 "${APP_DIR}/${BIN_NAME}.desktop"
command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database "$APP_DIR" >/dev/null 2>&1 || true

if [ "$CREATE_SHORTCUT" = true ]; then
  DESKTOP_DIR="$HOME/Desktop"
  if command -v xdg-user-dir >/dev/null 2>&1; then
    DESKTOP_DIR="$(xdg-user-dir DESKTOP 2>/dev/null || echo "$HOME/Desktop")"
  fi
  mkdir -p "$DESKTOP_DIR"
  SHORTCUT_PATH="${DESKTOP_DIR}/${BIN_NAME}.desktop"
  printf '%s' "$DESKTOP_CONTENT" > "$SHORTCUT_PATH"
  chmod +x "$SHORTCUT_PATH"
  if command -v gio >/dev/null 2>&1; then
    gio set "$SHORTCUT_PATH" metadata::trusted true >/dev/null 2>&1 || true
  fi
  echo "Desktop shortcut created: ${SHORTCUT_PATH}"
fi

echo
echo "Installed ${APP_NAME} to: ${TARGET_BIN}"

# Remove wizard script if it was saved as a file
if [ -n "$SCRIPT_PATH" ] && [ -f "$SCRIPT_PATH" ]; then
  rm -f -- "$SCRIPT_PATH"
  echo "Removed installer wizard (${SCRIPT_PATH})."
fi

echo "Done! Launch '${APP_NAME}' from your application menu or Desktop."
