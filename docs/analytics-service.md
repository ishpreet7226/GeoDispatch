# Analytics Service

> Kafka event consumer for trip lifecycle aggregation and historical metrics persistence.

---

## Responsibilities

1. Consume all Kafka topics (trip events, location updates, pricing events)
2. Aggregate real-time metrics: matching latency, regional demand, conversion rate
3. Persist aggregated data to PostgreSQL for historical dashboards
4. Expose a REST API for Grafana and dashboard queries
5. Maintain regional demand density data for surge pricing heatmaps

---

## Consumed Topics

| Topic | Purpose |
|---|---|
| `ride.requested` | Track demand, compute matching latency start time |
| `driver.reserved` | Compute matching latency (end time), conversion tracking |
| `ride.unmatched` | Track unmatched rate by region |
| `trip.created` | Trip volume by region and hour |
| `trip.completed` | Trip completion rate, fare distribution |
| `trip.cancelled` | Cancellation rate by stage |
| `pricing.updated` | Surge multiplier history |
| `driver.location_updated` (sampled) | Regional driver density heatmap |

**Consumer group:** `analytics-service-cg`

**Processing mode:** Batch aggregation. Eventual consistency is acceptable (dashboards may be 30–60 seconds stale).

---

## Key Metrics Computed

### 1. Matching Latency

Measured as: time from `ride.requested` event timestamp to `driver.reserved` event timestamp.

Stored per `region_id` and 5-minute bucket. Exposed as P50/P95/P99 in Grafana.

### 2. Trip Conversion Rate

```
conversion_rate = trips_completed / ride_requests_submitted  (over 1 hour)
```

A low conversion rate indicates either:
- Not enough drivers online
- High surge deterring riders from completing requests
- Technical issues in matching

### 3. Regional Demand Density

Aggregated from `ride.requested` events, bucketed by `region_id` and 5-minute windows. Used to generate a heatmap Grafana panel.

### 4. Surge Multiplier History

Persisted from `pricing.updated` events. Allows time-series visualization of surge by region.

### 5. Average Trip Duration and Fare

Computed from completed trip events:
```
avg_duration = mean(completed_at - started_at)
avg_fare     = mean(final_fare)
```

---

## REST Endpoints

| Method | Path | Description |
|---|---|---|
| GET | `/analytics/summary` | High-level metrics (last 24h) |
| GET | `/analytics/regions/:id/surge-history` | Surge history for a region |
| GET | `/analytics/matching-latency` | Matching latency percentiles |
| GET | `/analytics/trips/volume` | Trip volume over time |

### GET `/analytics/summary`

**Response `200`:**
```json
{
  "period": "last_24h",
  "trips_completed": 1842,
  "trips_cancelled": 147,
  "conversion_rate": 0.87,
  "avg_matching_latency_ms": 145,
  "p99_matching_latency_ms": 480,
  "avg_fare": 14.25,
  "peak_surge_multiplier": 2.3,
  "active_regions": 42
}
```

---

## Data Model (PostgreSQL)

```sql
-- Aggregated trip metrics per 5-minute window
CREATE TABLE trip_metrics (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    window_start    TIMESTAMPTZ NOT NULL,
    region_id       TEXT,
    trips_requested INTEGER DEFAULT 0,
    trips_matched   INTEGER DEFAULT 0,
    trips_completed INTEGER DEFAULT 0,
    trips_cancelled INTEGER DEFAULT 0,
    avg_matching_ms DOUBLE PRECISION,
    p95_matching_ms DOUBLE PRECISION,
    avg_fare        NUMERIC(10,2),
    created_at      TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX idx_trip_metrics_window ON trip_metrics(window_start DESC);
CREATE INDEX idx_trip_metrics_region ON trip_metrics(region_id, window_start DESC);

-- Regional demand snapshots
CREATE TABLE demand_snapshots (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    region_id     TEXT NOT NULL,
    driver_count  INTEGER,
    request_count INTEGER,
    snapshot_at   TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX idx_demand_region_time ON demand_snapshots(region_id, snapshot_at DESC);
```

---

## Prometheus Metrics

```
geodispatch_analytics_events_processed_total{topic}     Counter
geodispatch_analytics_kafka_lag                         Gauge
geodispatch_analytics_db_write_duration_seconds         Histogram
geodispatch_analytics_active_regions                    Gauge
```

---

## Scaling Considerations

- Analytics Service has the highest Kafka consumption volume (all topics).
- Use Kafka consumer group lag as the primary health signal — acceptable lag is 30–60 seconds.
- At extreme scale: migrate from PostgreSQL to ClickHouse or TimescaleDB for time-series aggregation.
- The Analytics Service should NOT be in the critical path for ride requests or matching.

---

## Failure Scenarios

| Scenario | Behavior |
|---|---|
| Service crash | Kafka offsets not committed → events reprocessed on restart; aggregations are idempotent (upsert by window) |
| PostgreSQL down | Analytics writes fail; metrics accumulate in-memory until DB recovers; alert fires |
| Kafka lag > 5 minutes | Dashboards show stale data; alert fires |
