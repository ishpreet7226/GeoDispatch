# Pricing Service

> Surge multiplier computation, rolling supply/demand algorithm, and gRPC API.

---

## Responsibilities

1. Compute per-region surge pricing multiplier every 30 seconds
2. Cache multipliers in Redis with 60-second TTL
3. Serve multipliers synchronously via gRPC (sub-5ms target)
4. Persist pricing history to PostgreSQL for dashboards
5. Publish `pricing.updated` events to Kafka on multiplier change
6. Apply peak-hour adjustments

---

## Surge Algorithm

### Mathematical Model

```
demand_rate  = requests_in_region_last_5min / 5       // requests per minute
supply_rate  = online_drivers_in_region               // current count

demand_ratio = demand_rate / max(supply_rate, 1)

// Piecewise linear multiplier
IF demand_ratio < 0.5:
    multiplier = 1.0

ELIF demand_ratio < 1.0:
    multiplier = 1.0 + (demand_ratio - 0.5) * 0.8    // 1.0x → 1.4x

ELIF demand_ratio < 2.0:
    multiplier = 1.4 + (demand_ratio - 1.0) * 0.6    // 1.4x → 2.0x

ELSE:
    multiplier = min(2.0 + (demand_ratio - 2.0) * 0.3, 3.5)  // cap at 3.5x

// Peak-hour adjustment (7-9 AM, 5-8 PM, 10 PM-2 AM)
IF current_hour IN peak_hours:
    multiplier = min(multiplier * 1.15, 3.5)
```

### Why Piecewise Linear?

- **Below 0.5 ratio**: supply far exceeds demand — no incentive needed.
- **0.5–1.0 ratio**: gentle signal to drivers (low surge unlikely to change rider behavior).
- **1.0–2.0 ratio**: meaningful surge — drivers earn more, some riders wait.
- **Above 2.0**: diminishing returns on driver incentive; cap at 3.5x for rider trust.

### Rolling Demand Window

```
// Every time a ride_request is received (via Kafka consumer):
ZADD region:requests:<region_id> <now_unix> <ride_request_id>

// Every 30s, during surge computation:
ZREMRANGEBYSCORE region:requests:<region_id> 0 <now-300>   // trim > 5 min old
demand = ZCARD region:requests:<region_id>
```

This gives an exact 5-minute rolling count without approximation.

### Regional Smoothing

Adjacent Geohash-5 cells can have discontinuous multipliers if one cell has high demand and its neighbor does not. To smooth:

```
base_multiplier = compute_surge(region)
neighbors = geohash_neighbors(region)  // 8 adjacent cells

neighbor_avg = average(compute_surge(n) for n in neighbors IF n has data)
final_multiplier = 0.7 * base_multiplier + 0.3 * neighbor_avg
```

This prevents a "pricing cliff" at cell boundaries.

---

## gRPC API

```protobuf
syntax = "proto3";

package pricing;

service PricingService {
  rpc GetSurgeMultiplier (SurgeRequest)  returns (SurgeResponse);
  rpc GetRegionPricing   (RegionRequest) returns (RegionPricingResponse);
}

message SurgeRequest {
  string region_id = 1;
}

message SurgeResponse {
  double multiplier      = 1;
  double base_fare       = 2;
  int64  computed_at     = 3;  // Unix timestamp
  bool   is_cached       = 4;
}

message RegionRequest {
  string region_id = 1;
}

message RegionPricingResponse {
  string region_id      = 1;
  double multiplier     = 2;
  int32  driver_count   = 3;
  int32  request_count  = 4;
  double demand_ratio   = 5;
  int64  computed_at    = 6;
}
```

**Latency target:** p99 < 5ms (Redis GET is ~0.3ms; gRPC overhead ~1ms; total well within budget).

---

## Redis Integration

```
// Write (Pricing Service background goroutine, every 30s):
SET pricing:surge:<region_id> <multiplier> EX 60

// Read (on gRPC call from Rider Service):
GET pricing:surge:<region_id>
// If miss: compute fresh, write, return
```

**Fallback:** If Redis is unreachable, serve from in-memory cache (stale tolerance: 5 minutes). Alert fires when fallback is active.

---

## Update Cycle (Background Goroutine)

```
Every 30 seconds:
  FOR EACH active_region IN known_regions:
    supply = SCARD("region:drivers:" + region)
    demand = ZCARD(ZRANGEBYSCORE("region:requests:" + region, now-300, now))
    multiplier = compute_surge(supply, demand) with smoothing + peak adjustment

    SET pricing:surge:<region> <multiplier> EX 60
    INSERT INTO pricing_history (region_id, multiplier, driver_count, request_count)
    IF multiplier changed significantly (>0.2 delta):
      PUBLISH pricing.updated to Kafka
```

**Active regions** are determined by: any region that has had a ride request or an online driver in the last 10 minutes.

---

## Kafka Integration

**Consumed topics:**
- `driver.location_updated` (sampled) — updates `region:drivers:<region>` set
- `ride.requested` — updates `region:requests:<region>` rolling sorted set

**Published topics:**
- `pricing.updated` — when multiplier changes by > 0.2 for a region

**Consumer group:** `pricing-service-cg`

---

## Data Model (PostgreSQL)

```sql
CREATE TABLE pricing_history (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    region_id     TEXT NOT NULL,
    multiplier    NUMERIC(4,2) NOT NULL,
    driver_count  INTEGER,
    request_count INTEGER,
    computed_at   TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX idx_pricing_region_time ON pricing_history(region_id, computed_at DESC);
```

---

## Prometheus Metrics

```
geodispatch_surge_multiplier{region_id}              Gauge
geodispatch_pricing_grpc_requests_total{status}      Counter
geodispatch_pricing_grpc_duration_seconds            Histogram
geodispatch_pricing_redis_hit_total                  Counter
geodispatch_pricing_redis_miss_total                 Counter
geodispatch_pricing_update_cycle_duration_seconds    Histogram
geodispatch_pricing_active_regions                   Gauge
```

---

## Scaling Considerations

- Pricing Service is read-heavy (many gRPC calls per second from Rider Service).
- Horizontal scaling is simple: all state lives in Redis, all replicas serve from the same cache.
- The update goroutine should only run on **one replica** (use a distributed leader lock in Redis to prevent duplicate updates from multiple replicas).
- For extreme scale (>10,000 regions): batch the update cycle, process regions in parallel goroutines with a semaphore to limit concurrency.

---

## Failure Scenarios

| Scenario | Behavior |
|---|---|
| Redis unavailable | Serve stale in-memory cache for up to 5 minutes; alert fires |
| PostgreSQL unavailable | History writes fail; surge computation unaffected |
| Kafka unavailable | Region tracking stops updating; surge uses stale Redis data |
| All retries exhausted (Rider) | Rider Service uses 1.0x fallback; logs warning |
