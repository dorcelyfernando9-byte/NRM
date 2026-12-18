#!/usr/bin/env sh
# Nova Runtime Manager (nrm) bootstrap installer
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/dorcelyfernando9-byte/nrm/main/install.sh | sh
#   curl -fsSL ... | sh -s -- --dir /usr/local/bin
#   NRM_VERSION=0.5.0 curl -fsSL ... | sh -s -- --dir ~/.local/bin

set -eu

NRM_VERSION="${NRM_VERSION:-latest}"
NRM_REPO="dorcelyfernando9-byte/nrm"
INSTALL_DIR=""

# Parse arguments (support --dir <path> and positional)
while [ $# -gt 0 ]; do
  case "$1" in
    --dir)
      if [ -z "${2:-}" ]; then
        echo "ERROR: --dir requires a path" >&2
        exit 1
      fi
      INSTALL_DIR="$2"
      shift 2
      ;;
    --dir=*)
      INSTALL_DIR="${1#--dir=}"
      shift
      ;;
    -h|--help)
      echo "Usage: install.sh [--dir <path>]"
      echo "  --dir <path>   Installation directory (default: ~/.local/bin)"
      exit 0
      ;;
    *)
      if [ -z "$INSTALL_DIR" ]; then
        INSTALL_DIR="$1"
      fi
      shift
      ;;
  esac
done

if [ -z "$INSTALL_DIR" ]; then
  INSTALL_DIR="${HOME}/.local/bin"
fi

os="$(uname -s | tr '[:upper:]' '[:lower:]')"
arch="$(uname -m)"
case "$arch" in
  x86_64)  arch="amd64" ;;
  aarch64|arm64) arch="arm64" ;;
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
    | grep '"tag_name"' | head -1 | sed 's/.*"tag_name": *"\([^"]*\)".*/\1/')"
  if [ -z "$NRM_VERSION" ]; then
    echo "ERROR: could not determine latest release tag" >&2
    exit 1
  fi
fi

v="${NRM_VERSION#v}"
url="https://github.com/${NRM_REPO}/releases/download/v${v}/nrm-${v}-${os}-${arch}.${ext}"
checksum_url="https://github.com/${NRM_REPO}/releases/download/v${v}/nrm-${v}-${os}-${arch}.${ext}.sha256"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

echo "→ Downloading NRM ${v} for ${os}/${arch}..."
curl -fsSL --progress-bar -o "${tmp}/nrm.${ext}" "$url"

# Mandatory SHA256 verification (set NRM_SKIP_VERIFY=1 to bypass at your own risk)
if [ "${NRM_SKIP_VERIFY:-0}" = "1" ]; then
  echo "! Skipping checksum verification (NRM_SKIP_VERIFY=1)" >&2
else
  if ! curl -fsSL -o "${tmp}/nrm.${ext}.sha256" "$checksum_url"; then
    echo "ERROR: could not download checksum file: $checksum_url" >&2
    exit 1
  fi
  echo "→ Verifying SHA256..."
  expected="$(awk '{print $1}' "${tmp}/nrm.${ext}.sha256")"
  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "${tmp}/nrm.${ext}" | awk '{print $1}')"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "${tmp}/nrm.${ext}" | awk '{print $1}')"
  else
    echo "ERROR: no sha256sum/shasum available to verify the download" >&2
    exit 1
  fi
  if [ -z "$expected" ] || [ "$actual" != "$expected" ]; then
    echo "ERROR: SHA256 mismatch (expected $expected, got $actual)" >&2
    exit 1
  fi
  echo "  ✓ checksum ok"
fi

echo "→ Extracting..."
if [ "$ext" = "zip" ]; then
  unzip -q "${tmp}/nrm.${ext}" -d "${tmp}/nrm"
else
  mkdir -p "${tmp}/nrm"
  tar -xzf "${tmp}/nrm.${ext}" -C "${tmp}/nrm" --strip-components=1 2>/dev/null \
    || tar -xzf "${tmp}/nrm.${ext}" -C "${tmp}/nrm"
fi

mkdir -p "$INSTALL_DIR"
if [ -f "${tmp}/nrm/nrm" ]; then
  cp "${tmp}/nrm/nrm" "${INSTALL_DIR}/nrm"
  chmod +x "${INSTALL_DIR}/nrm"
elif [ -f "${tmp}/nrm/nrm.exe" ]; then
  cp "${tmp}/nrm/nrm.exe" "${INSTALL_DIR}/nrm.exe"
else
  found="$(find "${tmp}" -name 'nrm' -o -name 'nrm.exe' 2>/dev/null | head -1)"
  if [ -n "$found" ]; then
    cp "$found" "${INSTALL_DIR}/$(basename "$found")"
    chmod +x "${INSTALL_DIR}/$(basename "$found")" 2>/dev/null || true
  else
    echo "ERROR: binary not found inside archive" >&2
    exit 1
  fi
fi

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
echo "    nrm doctor"
echo "    nrm use go@latest"
echo "    nrm use java@21"
echo "    nrm ui"
