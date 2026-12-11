#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
GO_IMAGE="${GO_IMAGE:-golang:1.24-alpine}"

if command -v go >/dev/null 2>&1; then
  echo "Running Go vet and tests with host Go toolchain..."
  cd "$REPO_ROOT"
  go vet ./...
  exec go test -v -count=1 ./... "$@"
fi

if ! command -v docker >/dev/null 2>&1; then
  echo "Error: neither local 'go' nor 'docker' is available." >&2
  exit 1
fi

echo "Running Go vet and tests inside ${GO_IMAGE}..."
mkdir -p "${REPO_ROOT}/.cache/go-mod" "${REPO_ROOT}/.cache/go-build"
exec docker run --rm -u "$(id -u):$(id -g)" \
  -e HOME=/tmp \
  -e GOPATH=/work/.cache/gopath \
  -e GOMODCACHE=/work/.cache/go-mod \
  -e GOCACHE=/work/.cache/go-build \
  -v "${REPO_ROOT}:/work" -w /work \
  "$GO_IMAGE" \
  sh -c 'go vet ./... && go test -v -count=1 ./... "$@"' -- "$@"
