#!/usr/bin/env bash
# scripts/benchmark.sh
# Run the full GeoDispatch benchmark suite sequentially.
# Results are saved to benchmarks/results/ with timestamps.
# Usage: ./scripts/benchmark.sh [BASE_URL]
#
# docs/benchmarks.md - "Running All Benchmarks"

set -euo pipefail

BASE_URL="${1:-http://localhost:8080}"
PRICING_URL="${PRICING_URL:-http://localhost:8084}"
RESULTS_DIR="$(git rev-parse --show-toplevel)/benchmarks/results"
TIMESTAMP=$(date +%Y%m%dT%H%M%S)

mkdir -p "$RESULTS_DIR"

echo "=== GeoDispatch Benchmark Suite ==="
echo "BASE_URL:    $BASE_URL"
echo "PRICING_URL: $PRICING_URL"
echo "Results dir: $RESULTS_DIR"
echo ""

run_benchmark() {
  local name="$1"
  local script="$2"
  local extra_args="${3:-}"
  local out="$RESULTS_DIR/${name}_${TIMESTAMP}.json"

  echo ">>> Starting: $name"
  k6 run \
    --out "json=$out" \
    --env BASE_URL="$BASE_URL" \
    --env PRICING_URL="$PRICING_URL" \
    $extra_args \
    "$(git rev-parse --show-toplevel)/benchmarks/${script}" \
    && echo "    PASSED: $name" \
    || echo "    FAILED: $name (see $out)"
  echo ""
}

run_benchmark "smoke"                   "smoke.js"
run_benchmark "driver_location_flood"   "driver_location_flood.js"
run_benchmark "ride_request_burst"      "ride_request_burst.js"
run_benchmark "concurrent_matching"     "concurrent_matching.js"
run_benchmark "pricing_throughput"      "pricing_throughput.js"

echo "=== Suite complete. Results in $RESULTS_DIR ==="
