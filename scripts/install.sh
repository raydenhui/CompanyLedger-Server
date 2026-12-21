#!/usr/bin/env bash
set -euo pipefail

VERSION="latest"
INSTALL_DIR="${HOME}/.local/bin"
REPO="raydenhui/CompanyLedger-Server"
DRY_RUN=0

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version) VERSION="$2"; shift 2 ;;
    --dir) INSTALL_DIR="$2"; shift 2 ;;
    --dry-run) DRY_RUN=1; shift ;;
    *) echo "Unknown flag: $1" >&2; exit 2 ;;
  esac
done

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) echo "Unsupported architecture: $ARCH" >&2; exit 1 ;;
esac
case "$OS" in
  linux|darwin) ;;
  *) echo "Unsupported OS: $OS (use scripts/install.ps1 on Windows)" >&2; exit 1 ;;
esac

if [[ "$VERSION" == "latest" ]]; then
  TAG="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" | sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n1)"
  [[ -n "$TAG" ]] || { echo "Failed to resolve latest release tag." >&2; exit 1; }
else
  TAG="$VERSION"
fi

ARCHIVE="companyledger-server-${TAG}-${OS}-${ARCH}.tar.gz"
BASE_URL="https://github.com/${REPO}/releases/download/${TAG}"
echo "Will install ${ARCHIVE} into ${INSTALL_DIR}/companyledger-server"

if [[ "$DRY_RUN" -eq 1 ]]; then
  exit 0
fi

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

curl -fsSL "${BASE_URL}/${ARCHIVE}" -o "${TMP_DIR}/${ARCHIVE}"
curl -fsSL "${BASE_URL}/checksums.txt" -o "${TMP_DIR}/checksums.txt"

EXPECTED="$(grep "  ${ARCHIVE}\$" "${TMP_DIR}/checksums.txt" | awk '{print $1}')"
[[ -n "$EXPECTED" ]] || { echo "Checksum entry missing for ${ARCHIVE}" >&2; exit 1; }
if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum "${TMP_DIR}/${ARCHIVE}" | awk '{print $1}')"
else
  ACTUAL="$(shasum -a 256 "${TMP_DIR}/${ARCHIVE}" | awk '{print $1}')"
fi
[[ "$EXPECTED" == "$ACTUAL" ]] || { echo "SHA256 mismatch for ${ARCHIVE}" >&2; exit 1; }

mkdir -p "$INSTALL_DIR"
tar -C "$TMP_DIR" -xzf "${TMP_DIR}/${ARCHIVE}"
install -m 0755 "${TMP_DIR}/companyledger-server" "${INSTALL_DIR}/companyledger-server"
echo "Installed: ${INSTALL_DIR}/companyledger-server"
echo "Start with: DATA_DIR=./data PORT=8080 ${INSTALL_DIR}/companyledger-server"
