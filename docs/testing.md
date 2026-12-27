# Testing strategy

For the web application run `npm ci`, `npm run build`, `npm test` and `npm run test:browser` from the repository root. Install the Chromium browser with `npx playwright-core install chromium` first. See the [application guide](../README.md) for Windows commands. The browser tests start a temporary server and use isolated browser contexts.

The following sections describe the original distributed testing plan, including proposed scenarios and targets. For the current runnable checks see [CI](../.github/workflows/ci.yml), [Go integration tests](../backend/tests/integration/) and [web tests](../tests/). Use `make test-integration` in a POSIX shell on a Docker-capable host with the regular Compose stack stopped. The target waits for infrastructure, runs migrations and creates topics before running the integration tests.

## Distributed test plan

> Unit tests, integration tests, load tests, chaos tests, and failure injection.

---

## Testing Philosophy

1. **Test behavior, not implementation** — test what a service does, not how it does it internally.
2. **Isolate unit tests** — pure business logic tested without any infrastructure.
3. **Integration tests use real infrastructure** — Redis, PostgreSQL, Kafka in Docker containers.
4. **Load tests measure quantitative SLOs** — every benchmark has a pass/fail threshold.
5. **Chaos tests validate failure recovery** — the system's behavior under failure is as important as its behavior under normal conditions.

---

## Unit Tests

**Scope:** Pure business logic, zero infrastructure dependencies.

**Location:** `backend/internal/<service>/` and `backend/pkg/`

**Framework:** Go standard `testing` package + `github.com/stretchr/testify/assert`

**Coverage target:** ≥ 80% for business logic packages. 0% for infrastructure adapters (tested via integration tests).

### Key Units to Test

#### Surge Pricing Formula (`pkg/pricing/surge.go`)

| Input | Expected Output |
|---|---|
| supply=10, demand=0 | 1.0x |
| supply=5, demand=5, hour=14 | 1.0x (balanced) |
| supply=2, demand=10, hour=18 | ~1.96x + 15% peak = ~2.25x |
| supply=1, demand=20 | capped at 3.5x |

#### Trip State Machine (`internal/trip/statemachine.go`)

| From Status | To Status | Expected |
|---|---|---|
| `accepted` | `in_progress` | Allowed |
| `accepted` | `cancelled` | Allowed |
| `in_progress` | `completed` | Allowed |
| `completed` | `accepted` | Rejected (422) |
| `in_progress` | `accepted` | Rejected (422) |

#### ETA Estimation (`pkg/geo/eta.go`)

| Input | Expected |
|---|---|
| distance=1.0 km | 172.8 seconds (~2.88 min) |
| distance=3.0 km | 518 seconds (~8.6 min) |
| distance=0.0 km | 0 seconds |

#### Geohash Region Assignment (`pkg/geo/geohash.go`)

| Input | Expected |
|---|---|
| lat=37.7749, lng=-122.4194 | first 5 chars of Geohash-5 cell |
| Two nearby points (<5km) | Same Geohash-5 cell |
| Two far points (>50km) | Different Geohash-5 cells |

#### JWT Generation and Validation (`pkg/auth/jwt.go`)

| Scenario | Expected |
|---|---|
| Valid token, unexpired | Parsed successfully |
| Valid token, expired | Returns error |
| Invalid signature | Returns error |
| Missing claims | Returns error |

---

## Integration Tests

**Scope:** Full service behavior with real infrastructure (Redis, PostgreSQL, Kafka) running in Docker.

**Location:** `tests/integration/`

**Framework:** `github.com/testcontainers/testcontainers-go`

**Run command:**
```bash
# Start infrastructure first
docker compose -f docker-compose.test.yml up -d

# Run integration tests
go test -tags=integration -v ./tests/integration/...
```

### Test: Driver Registration and Location Update

```
1. Register driver via POST /drivers/register
2. Login via POST /drivers/login → JWT
3. Connect WebSocket /ws/driver with JWT
4. Send location update message
5. Assert: GEORADIUS returns driver within 100m of sent coordinates
6. Assert: HGETALL driver:<id> contains correct lat/lng and last_seen
7. Assert: driver.location_updated event appears in Kafka topic
```

### Test: Full Ride Request → Match → Trip Creation

```
1. Register and go online (50 drivers with known locations)
2. Register rider → login
3. POST /rides with pickup at known location
4. Assert: ride_requests row in PostgreSQL with status=pending
5. Assert: ride.requested event in Kafka
6. Wait (up to 5s) for Matching Service to process
7. Assert: driver.reserved event in Kafka
8. Assert: trips row in PostgreSQL with status=accepted
9. Assert: No driver double-booked (all assigned driver_ids unique)
```

### Test: Double-Booking Prevention

```
1. Register 1 driver online
2. Submit 10 simultaneous ride requests (goroutines)
3. Assert: Exactly 1 trip created
4. Assert: driver.reserved published exactly once
5. Assert: 9 ride.unmatched events published
```

### Test: Surge Pricing Computation

```
1. Inject 20 ride requests into region "9q8yy" (via Redis directly)
2. Set region:drivers:9q8yy = 2 (only 2 drivers)
3. Trigger Pricing Service update cycle
4. Assert: pricing:surge:9q8yy > 1.4 in Redis
5. Assert: pricing_history row inserted in PostgreSQL
```

### Test: Optimistic Lock Conflict on Trip

```
1. Create trip with version=1, status=accepted
2. Two goroutines simultaneously PATCH status to in_progress with version=1
3. Assert: Exactly one succeeds (200)
4. Assert: Exactly one fails (409 Conflict)
5. Assert: Trip version=2 in database
```

### Test: DLQ on Processing Failure

```
1. Configure consumer to always fail (fault injection)
2. Publish one ride.requested message
3. Wait for 3 retry attempts
4. Assert: Message appears in ride.requested.dlq topic
5. Assert: DLQ message contains original payload + error metadata
```

---

## Load Tests

See [benchmarks.md](benchmarks.md) for all k6 scenarios, configuration, and expected results.

**Summary of load test scenarios:**
1. `driver_location_flood.js` — 1,000 drivers, 5 minutes
2. `ride_request_burst.js` — 200 riders, 3 minutes
3. `concurrent_matching.js` — 200 riders vs. 50 drivers, 2 minutes
4. `pricing_throughput.js` — 200 VUs, gRPC only, 1 minute
5. `smoke.js` — 10 VUs, 30 seconds (runs in CI)

---

## Chaos Tests

Chaos testing validates that the system degrades gracefully and recovers correctly under infrastructure failures.

**Location:** `tests/chaos/scenarios.md` (procedure documentation) + manual execution scripts.

### Scenario 1: Redis Failure

```
1. Start system with 50 drivers online and 5 pending ride requests
2. docker stop redis
3. Assert:
   - Pricing Service falls back to in-memory cache (1.0x default)
   - New ride requests return 503 or fall back to default pricing
   - Matching Service logs Redis connection error, pauses matching
4. docker start redis
5. Assert:
   - Redis reconnects within 5 seconds
   - New drivers can go online
   - Matching resumes processing
6. Assert: No data corruption in PostgreSQL
```

### Scenario 2: Kafka Broker Death

```
1. Produce 1,000 ride.requested events
2. Kill the Kafka broker: docker kill kafka
3. Assert:
   - Producers log errors and buffer events
   - Consumers pause (can't fetch new messages)
4. docker start kafka
5. Assert:
   - Kafka recovers (ISR replication = no data loss)
   - Consumers resume from last committed offset
   - No events are duplicated (idempotent processing)
```

### Scenario 3: Matching Service Crash Mid-Lock

```
1. Configure Matching Service to crash after acquiring lock but before publishing (via fault injection env var)
2. Submit ride request
3. Assert: Driver lock expires after 10 seconds (Redis TTL)
4. Assert: Driver is available again in GEO index
5. Restart Matching Service
6. Submit new ride request
7. Assert: Same driver can be matched again
```

### Scenario 4: Trip Service Crash Mid-Insert

```
1. Configure Trip Service to crash after PostgreSQL insert but before Kafka publish
2. Process driver.reserved event
3. Assert: Trip row exists in PostgreSQL
4. Restart Trip Service
5. Assert: driver.reserved event is reprocessed (offset not committed)
6. Assert: No duplicate trip created (ON CONFLICT DO NOTHING)
7. Assert: trip.created published exactly once after recovery
```

### Scenario 5: Network Degradation

```
1. Add 500ms artificial latency to matching-service network interface:
   tc netem delay 500ms 50ms distribution normal
2. Run ride_request_burst.js (100 VUs, 1 minute)
3. Assert: p99 matching latency degrades predictably (< 1500ms)
4. Assert: Prometheus alert fires (matching_latency_p99 > 500ms)
5. Remove latency: tc netem del
6. Assert: System recovers within 30 seconds
```

---

## Failure Injection (Development)

Use the `FAULT_INJECTION_RATE` environment variable to randomly fail operations without stopping infrastructure. This tests error handling code paths.

```env
FAULT_INJECTION_RATE=0.05   # 5% of operations will randomly fail
```

Injected in key operations:
- Redis GEO writes
- Kafka produce calls
- PostgreSQL writes
- gRPC calls to Pricing Service

---

## Test Coverage Targets

| Package | Target Coverage |
|---|---|
| `pkg/geo` | 95% |
| `pkg/auth` | 90% |
| `internal/trip/statemachine` | 95% |
| `internal/pricing/surge` | 95% |
| `internal/matching/algorithm` | 85% |
| `pkg/kafka` | 60% (integration tested) |
| `pkg/redis` | 60% (integration tested) |

---

## CI Test Pipeline

```yaml
# .github/workflows/ci.yml
jobs:
  unit-tests:
    - go test -race -coverprofile=coverage.out ./...
    - go tool cover -func=coverage.out

  lint:
    - golangci-lint run ./...
    - go vet ./...

  integration-tests:
    services: [postgres, redis, kafka]
    - go test -tags=integration ./tests/integration/...

  smoke-test:
    - docker compose up -d
    - ./scripts/wait-healthy.sh
    - k6 run benchmarks/smoke.js

  security:
    - trivy image scan
    - gosec ./...
```
