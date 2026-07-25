#!/usr/bin/env bash
# scripts/wait-healthy.sh
# Wait for all GeoDispatch services to report healthy before running tests.
# Usage: ./scripts/wait-healthy.sh [max_wait_seconds]
#
# docs/deployment.md - "Development Utilities"

set -euo pipefail

MAX_WAIT="${1:-120}"
SLEEP_INTERVAL=3

services=(
  "gateway:8080"
  "driver-service:8081"
  "rider-service:8082"
  "matching-service:8083"
  "pricing-service:8084"
  "trip-service:8085"
  "notification-service:8086"
  "analytics-service:8087"
)

wait_for_service() {
  local name="$1"
  local host="$2"
  local port="$3"
  local url="http://${host}:${port}/healthz"
  local elapsed=0

  echo -n "Waiting for $name at $url ... "
  while ! curl -sf "$url" > /dev/null 2>&1; do
    sleep "$SLEEP_INTERVAL"
    elapsed=$((elapsed + SLEEP_INTERVAL))
    if [ "$elapsed" -ge "$MAX_WAIT" ]; then
      echo "TIMEOUT after ${elapsed}s"
      return 1
    fi
    echo -n "."
  done
  echo " OK (${elapsed}s)"
}

all_ok=true
for svc in "${services[@]}"; do
  name="${svc%%:*}"
  port="${svc##*:}"
  wait_for_service "$name" "localhost" "$port" || all_ok=false
done

if [ "$all_ok" = false ]; then
  echo ""
  echo "ERROR: One or more services failed to become healthy."
  exit 1
fi

echo ""
echo "All services are healthy."
