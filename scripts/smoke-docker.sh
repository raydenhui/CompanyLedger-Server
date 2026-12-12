#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
IMAGE_TAG="${IMAGE_TAG:-companyledger-server:smoke}"
PORT="${PORT:-18080}"
CONTAINER_NAME="cl-server-smoke-$$"
TMP_DATA="$(mktemp -d)"

cleanup() {
  docker rm -f "$CONTAINER_NAME" >/dev/null 2>&1 || true
  rm -rf "$TMP_DATA"
}
trap cleanup EXIT

chmod 0777 "$TMP_DATA"
echo "Building ${IMAGE_TAG}..."
docker build -t "$IMAGE_TAG" "$REPO_ROOT"

echo "Starting container ${CONTAINER_NAME} on 127.0.0.1:${PORT}..."
LOCALTIME_ARG=()
if [[ -f /etc/localtime ]]; then
  LOCALTIME_ARG=(-v "/etc/localtime:/etc/localtime:ro")
fi
docker run -d --name "$CONTAINER_NAME" \
  --security-opt no-new-privileges:true \
  -p "127.0.0.1:${PORT}:8080" \
  -v "${TMP_DATA}:/data" \
  "${LOCALTIME_ARG[@]}" \
  -e FC_NAME="Smoke Test FC" \
  "$IMAGE_TAG" >/dev/null

for _ in $(seq 1 30); do
  if curl -fsS "http://127.0.0.1:${PORT}/api/v1/health" >/dev/null 2>&1; then
    break
  fi
  sleep 0.5
done

echo "Health headers and response:"
HEALTH_FULL="$(curl -fsSi "http://127.0.0.1:${PORT}/api/v1/health")"
printf '%s\n' "$HEALTH_FULL"
if ! grep -qi '^Content-Security-Policy:' <<<"$HEALTH_FULL"; then
  echo "Missing Content-Security-Policy header on /api/v1/health" >&2
  exit 1
fi
if ! grep -qi '^Cache-Control:.*no-store' <<<"$HEALTH_FULL"; then
  echo "Missing Cache-Control: no-store header on /api/v1/health" >&2
  exit 1
fi
if ! grep -q '"server_time"' <<<"$HEALTH_FULL"; then
  echo "Missing server_time field in /api/v1/health" >&2
  exit 1
fi

for asset in "/" "/styles.css" "/i18n.js" "/app.js" "/charts.js"; do
  code="$(curl -s -o /dev/null -w "%{http_code}" "http://127.0.0.1:${PORT}${asset}")"
  if [[ "$code" != "200" ]]; then
    echo "Expected HTTP 200 for ${asset}, got ${code}" >&2
    exit 1
  fi
  echo "Asset OK: ${asset} -> ${code}"
done

echo "Image size:"
docker image inspect "$IMAGE_TAG" --format '{{.Size}}' | awk '{printf "%.2f MB\n", $1/1048576}'
echo "Live container memory stats:"
docker stats --no-stream --format 'Name={{.Name}} MemUsage={{.MemUsage}} MemPerc={{.MemPerc}}' "$CONTAINER_NAME"
