#!/usr/bin/env sh
# Nova Runtime Manager (nrm) bootstrap installer
# Usage:  curl -fsSL https://raw.githubusercontent.com/dorcelyfernando9-byte/nrm/main/install.sh | sh
# or:     curl -fsSL https://raw.githubusercontent.com/dorcelyfernando9-byte/nrm/main/install.sh | sh -s -- --dir /usr/local/bin

set -eu

NRM_VERSION="${NRM_VERSION:-latest}"
NRM_REPO="dorcelyfernando9-byte/nrm"
INSTALL_DIR="${1:-}"
if [ -z "$INSTALL_DIR" ]; then
  INSTALL_DIR="${HOME}/.local/bin"
fi

os="$(uname -s | tr '[:upper:]' '[:lower:]')"
arch="$(uname -m)"
case "$arch" in
  x86_64)  arch="amd64" ;;
  aarch64) arch="arm64" ;;
  arm64)   arch="arm64" ;;
  *)
    echo "ERROR: unsupported architecture: $arch" >&2
    exit 1
    ;;
esac

case "$os" in
  linux|darwin) ;;
  msys*|mingw*|cygwin*) os="windows" ;;
  *)
    echo "ERROR: unsupported OS: $os" >&2
    exit 1
    ;;
esac

ext="tar.gz"
[ "$os" = "windows" ] && ext="zip"

if [ "$NRM_VERSION" = "latest" ]; then
  NRM_VERSION="$(curl -fsSL "https://api.github.com/repos/${NRM_REPO}/releases/latest" \
    | grep '"tag_name"' | sed 's/.*"tag_name": *"\([^"]*\)".*/\1/')"
fi

v="${NRM_VERSION#v}"
url="https://github.com/${NRM_REPO}/releases/download/v${v}/nrm-${v}-${os}-${arch}.${ext}"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

echo "→ Downloading NRM ${v} for ${os}/${arch}..."
curl -fsSL --progress-bar -o "${tmp}/nrm.${ext}" "$url"

echo "→ Extracting..."
if [ "$ext" = "zip" ]; then
  unzip -q "${tmp}/nrm.${ext}" -d "${tmp}/nrm"
else
  mkdir -p "${tmp}/nrm"
  tar -xzf "${tmp}/nrm.${ext}" -C "${tmp}/nrm" --strip-components=1
fi

mkdir -p "$INSTALL_DIR"
cp "${tmp}/nrm/nrm" "${INSTALL_DIR}/nrm" 2>/dev/null || cp "${tmp}/nrm/nrm.exe" "${INSTALL_DIR}/nrm.exe" 2>/dev/null
chmod +x "${INSTALL_DIR}/nrm" 2>/dev/null || true

echo "✓ Nova Runtime Manager (nrm) ${v} installed to ${INSTALL_DIR}"

case ":${PATH}:" in
  *":${INSTALL_DIR}:"*) ;;
  *)
    echo ""
    echo "  Add to your PATH:"
    echo "    export PATH=\"${INSTALL_DIR}:\$PATH\""
    echo ""
    ;;
esac

echo "  Quick start:"
echo "    nrm sysinfo"
echo "    nrm discover zig"
echo "    nrm use go@latest"
echo "    nrm ui"
