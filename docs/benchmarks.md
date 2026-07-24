# Benchmarks

> k6 load test scenarios, performance targets, measurement methodology, and expected results.

---

## Objectives

The benchmark suite answers five engineering questions:

1. What is the p99 latency for driver matching under 500 concurrent ride requests?
2. What is the maximum driver location update throughput before Redis becomes a bottleneck?
3. How does Kafka consumer lag behave under 5,000 events/second?
4. What is the end-to-end latency from ride request submission to trip creation?
5. What is the pricing service throughput at full Redis cache hit?

---

## Tool: k6

k6 is used for all load tests. Key reasons:
- JavaScript test scripts — readable and version-controlled
- Native WebSocket support (`k6/ws`)
- Built-in P50/P95/P99 histogram reporting
- Prometheus remote-write output for unified dashboards

```bash
# Install k6
brew install k6

# Run a scenario
k6 run benchmarks/ride_request_burst.js

# Run with Prometheus output
k6 run --out prometheus=namespace=k6 benchmarks/ride_request_burst.js
```

---

## Scenario 1: Driver Location Flood

**File:** `benchmarks/driver_location_flood.js`

**Goal:** Measure maximum WebSocket location update throughput.

**Configuration:**
```
Virtual Users: 1,000 (simulating 1,000 online drivers)
Duration:      5 minutes
Rate:          Each VU sends 1 location update per 2 seconds
Peak rate:     500 messages/second sustained
```

**What it measures:**
- WebSocket connection establishment time
- Redis `GEOADD` latency under load
- Driver Service goroutine count (watch for leaks)
- Redis memory growth rate

**Expected results:**
| Metric | Expected |
|---|---|
| WS connections established | 1,000 (no failures) |
| Redis GEOADD p99 | < 5ms |
| Driver Service goroutine count | ~3,000 (3 per connection) |
| Redis memory increase | ~100 bytes per driver entry |

---

## Scenario 2: Ride Request Burst

**File:** `benchmarks/ride_request_burst.js`

**Goal:** Measure end-to-end ride request latency under concurrent load.

**Configuration:**
```
Pre-condition:  500 simulated drivers online (from Scenario 1)
Virtual Users:  200 riders
Duration:       3 minutes
Think time:     2 seconds between requests per VU
Peak rate:      ~100 ride requests/second
```

**What it measures:**
- HTTP POST `/rides` response time
- Kafka produce latency for `ride.requested`
- Matching Service consumer lag
- End-to-end: POST → trip created in PostgreSQL (measure via polling)

**Expected results:**
| Metric | Expected |
|---|---|
| HTTP POST p99 | < 150ms |
| Match success rate | > 95% |
| Kafka lag (matching-service-cg) | < 200 messages |
| End-to-end match time p99 | < 500ms |

---

## Scenario 3: Concurrent Matching Stress

**File:** `benchmarks/concurrent_matching.js`

**Goal:** Verify zero double-bookings under high concurrent match attempts.

**Configuration:**
```
Pre-condition:  50 drivers online
Virtual Users:  200 riders (all sending simultaneously, no think time)
Duration:       2 minutes
```

**What it measures:**
- Lock contention rate (`lock_failed_total` / `lock_acquired_total`)
- Double-booking rate (zero expected)
- Retry rate by attempt number
- Unmatched ride rate (some rides will not find drivers — acceptable)

**Correctness check:**
After the run, query PostgreSQL:
```sql
-- Should return 0 rows
SELECT driver_id, COUNT(*) as trips
FROM trips
WHERE status NOT IN ('cancelled', 'completed')
GROUP BY driver_id
HAVING COUNT(*) > 1;
```

**Expected results:**
| Metric | Expected |
|---|---|
| Double-bookings | 0 (hard requirement) |
| Lock contention rate | < 30% (some expected) |
| Matching p99 | < 400ms |
| Unmatched rate | < 50% (many riders per few drivers) |

---

## Scenario 4: Pricing Service Throughput

**File:** `benchmarks/pricing_throughput.js`

**Goal:** Verify pricing gRPC serves at > 10,000 RPS with < 5ms p99.

**Configuration:**
```
Virtual Users: 200
Duration:      1 minute
Action:        Each VU calls GetSurgeMultiplier continuously
```

**Expected results:**
| Metric | Expected |
|---|---|
| Throughput | > 10,000 RPS |
| gRPC p50 | < 1ms |
| gRPC p99 | < 5ms |
| Redis cache hit rate | > 99% |

---

## Scenario 5: Smoke Test (CI)

**File:** `benchmarks/smoke.js`

**Goal:** Quick regression check on every pull request. Must complete in < 60 seconds.

**Configuration:**
```
Virtual Users: 10
Duration:      30 seconds
Action:        Basic ride request flow (register, login, POST /rides)
```

**Pass criteria:**
- Error rate < 1%
- p99 HTTP < 500ms
- No panics in service logs

---

## Running All Benchmarks

```bash
# Run the full benchmark suite (sequential)
./scripts/benchmark.sh

# Output:
# results/driver_location_flood_<timestamp>.json
# results/ride_request_burst_<timestamp>.json
# results/concurrent_matching_<timestamp>.json
# results/pricing_throughput_<timestamp>.json
```

---

## Interpreting Results

### Key Percentiles

| Percentile | Meaning |
|---|---|
| P50 (median) | Typical user experience |
| P95 | 95% of requests faster than this |
| P99 | 99% of requests faster than this — near-worst case |
| Max | Worst single request (often an outlier) |

For a distributed system, P99 is the most important SLO metric. A high P99 indicates tail latency problems, often caused by:
- Kafka consumer rebalancing
- Redis connection pool exhaustion
- PostgreSQL lock contention
- GC pauses (Go)

### Using pprof During Benchmarks

```bash
# Capture CPU profile from matching service during load test
go tool pprof http://localhost:8083/debug/pprof/profile?seconds=30

# Capture goroutine profile (check for leaks)
go tool pprof http://localhost:8083/debug/pprof/goroutine

# View in web UI
go tool pprof -http=:8082 profile.pb.gz
```

---

## Expected Benchmark Results Table

*To be filled in after implementation with actual measured values.*

| Scenario | Metric | Target | Actual | Pass? |
|---|---|---|---|---|
| Location Flood | WS throughput | ≥ 500 msg/s | — | — |
| Location Flood | Redis GEOADD p99 | < 5ms | — | — |
| Ride Request Burst | HTTP POST p99 | < 150ms | — | — |
| Ride Request Burst | Match p99 | < 500ms | — | — |
| Concurrent Matching | Double-bookings | 0 | — | — |
| Pricing Throughput | RPS | ≥ 10,000 | — | — |
| Pricing Throughput | gRPC p99 | < 5ms | — | — |

---

## CI Integration

The smoke test runs on every PR:
```yaml
# .github/workflows/ci.yml
- name: Smoke test
  run: |
    docker compose up -d
    ./scripts/wait-healthy.sh
    k6 run benchmarks/smoke.js --exit-on-running
    exit $(k6 run --out json=results/smoke.json benchmarks/smoke.js; echo $?)
```

Full benchmark suite runs nightly on `main`. Alert if P99 regresses > 20% from last baseline.
