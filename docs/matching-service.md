# Matching Service

> Geospatial driver search, distributed lock reservation, retry logic, and failure recovery.

---

## Responsibilities

1. Consume `ride.requested` events from Kafka
2. Query Redis GEO for the nearest available drivers
3. Atomically reserve a driver using a distributed lock (`SET NX EX`)
4. Retry with expanding radius if no driver is found
5. Publish `driver.reserved` on success or `ride.unmatched` after exhausting retries

---

## Algorithm

### High-Level Pseudocode

```
FUNCTION FindAndReserveDriver(ride_request):
  pickup = (pickup_lat, pickup_lng)
  radius = 2km          // initial search radius
  max_retries = 3
  retry_delay = 5s

  FOR attempt IN 1..max_retries:

    candidates = REDIS.GEORADIUS(
      key    = "drivers:geo",
      lng    = pickup.lng,
      lat    = pickup.lat,
      radius = radius,
      unit   = km,
      opts   = [WITHCOORD, WITHDIST, ASC, COUNT=10]
    )

    FOR candidate IN candidates:
      meta = REDIS.HGETALL("driver:" + candidate.id)

      IF meta.status != "online":
        CONTINUE

      IF (now - meta.last_seen) > 30s:
        CONTINUE    // stale heartbeat — driver implicitly offline

      lock_key = "driver:" + candidate.id + ":lock"
      acquired = REDIS.SET(lock_key, ride_request.id, NX=true, EX=10)

      IF acquired:
        REDIS.HSET("driver:" + candidate.id,
          "status",  "reserved",
          "trip_id", ride_request.id
        )
        eta = estimate_eta(candidate.distance_km)

        KAFKA.Publish("driver.reserved", {
          driver_id:       candidate.id,
          ride_request_id: ride_request.id,
          eta_seconds:     eta
        })

        RETURN { driver_id: candidate.id, eta: eta }

    // No driver found this attempt — expand radius
    radius = radius * 1.5
    SLEEP(retry_delay)

  // All retries exhausted
  KAFKA.Publish("ride.unmatched", { ride_request_id: ride_request.id })
  RETURN { error: "no_driver_available" }
```

---

## ETA Estimation

ETA uses a simplified speed model (not a routing API):

```
eta_seconds = (distance_km / 25.0) * 3600   // assume 25 km/h urban average
eta_seconds = eta_seconds * 1.2              // 20% traffic buffer
```

**Engineering note:** Production systems use OSRM or Google Maps Directions API for routed ETA. This simplification is documented and acceptable for this project scope.

---

## Distributed Lock: Double-Booking Prevention

The `SET NX EX` command is **atomic** in Redis. Only one concurrent caller can set a key that does not exist.

### Why Redis over PostgreSQL `SELECT FOR UPDATE`?

| Approach | Latency | Notes |
|---|---|---|
| Redis `SET NX EX` | ~0.3ms | Single command, no round-trips |
| PostgreSQL `SELECT FOR UPDATE` | ~5ms | Requires transaction + network round-trip |
| Application-level mutex | ~0ms | Does not work across multiple service instances |

Redis is the correct tool here. The lock key is `driver:<id>:lock`, value is `ride_request_id`, TTL is 10 seconds.

### Secondary Safety Net (PostgreSQL)

When Trip Service creates a trip record, it uses:

```sql
INSERT INTO trips (id, ride_request_id, ...)
VALUES (...)
ON CONFLICT (ride_request_id) DO NOTHING;
```

The `UNIQUE` constraint on `ride_request_id` catches any edge case where the Redis lock failed to serialize two concurrent matchers.

---

## Failure Recovery

| Failure Scenario | What Happens |
|---|---|
| Matching Service crashes after acquiring lock, before publishing `driver.reserved` | Lock TTL (10s) expires automatically; driver returns to pool |
| Matching Service crashes mid-retry | Kafka offset not committed; event reprocessed from beginning on restart |
| Driver goes offline during reservation window | `driver.status_changed` event triggers Trip Service to cancel the trip |
| All 3 retry attempts exhausted | `ride.unmatched` published; Rider Service notifies rider |

---

## Time Complexity

| Operation | Complexity | Notes |
|---|---|---|
| GEORADIUS (10 candidates) | O(N + log M) | N=10 (COUNT limit), M=sorted set size |
| HGETALL per candidate | O(F) | F = ~6 fields (constant) |
| SET NX (lock attempt) | O(1) | Atomic, single-threaded Redis |
| Total per ride request | O(10 × F + log M) | Effectively O(log M) at scale |

---

## Kafka Integration

**Consumed topics:**
- `ride.requested` — triggers matching

**Published topics:**
- `driver.reserved` — successful match
- `ride.unmatched` — no driver found after all retries

**Consumer group:** `matching-service-cg`

**Processing mode:** Sequential per Kafka partition. Partition key is `rider_id`, so all requests from the same rider are ordered.

---

## Prometheus Metrics

```
geodispatch_matching_latency_seconds{attempt}     Histogram
geodispatch_matching_success_total                Counter
geodispatch_matching_failure_total                Counter
geodispatch_matching_retry_total{attempt}         Counter
geodispatch_lock_acquisition_success_total        Counter
geodispatch_lock_acquisition_failure_total        Counter
geodispatch_georadius_duration_seconds            Histogram
geodispatch_unmatched_rides_total                 Counter
```

---

## Scaling Considerations

- Matching pods are stateless — all state lives in Redis and Kafka.
- Scale by increasing Kafka partition count on `ride.requested`; each partition is processed by exactly one consumer replica at a time.
- Redis GEO is the shared bottleneck. At >10,000 concurrent drivers: shard by geographic region key prefix (`drivers:geo:us-east`, etc.). Matching Service routes to the correct shard based on pickup coordinates.
- Lock contention increases with concurrent match volume. Monitor `lock_acquisition_failure_total` — a high ratio indicates radius collisions; tune initial radius or increase `COUNT` limit.
