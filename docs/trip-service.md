# Trip Service

> Trip state machine, PostgreSQL persistence, optimistic locking, and fare computation.

---

## Responsibilities

1. Consume `driver.reserved` events from Kafka → create trip records in PostgreSQL
2. Enforce the trip state machine (valid transitions only)
3. Expose REST endpoints for state transitions (accept, start, complete, cancel)
4. Use optimistic locking (`version` column) to prevent concurrent state corruption
5. Compute final fare on trip completion
6. Publish trip lifecycle events to Kafka
7. Provide trip history and status query endpoints

---

## Trip State Machine

```
requested ──accept──► accepted ──start──► in_progress ──complete──► completed
     │                   │                     │
     └────cancel──────────┴────────cancel───────┘
                                               ↓
                                           cancelled
```

**Valid transitions:**

| From | To | Actor |
|---|---|---|
| `accepted` | `in_progress` | Driver |
| `accepted` | `cancelled` | Driver or Rider |
| `in_progress` | `completed` | Driver |
| `in_progress` | `cancelled` | System (emergency only) |

**Invalid transitions** (rejected with `422`):
- Any reverse transition (`completed → accepted`)
- Skipping states (`accepted → completed`)

---

## REST Endpoints

| Method | Path | Auth | Description |
|---|---|---|---|
| GET | `/trips/:id` | JWT | Get trip details |
| PATCH | `/trips/:id/status` | JWT | Transition trip state |
| GET | `/trips/history` | JWT | Paginated trip history for current user |

### GET `/trips/:id`

**Response `200`:**
```json
{
  "trip_id": "uuid",
  "status": "in_progress",
  "rider": { "id": "uuid", "name": "Alice" },
  "driver": { "id": "uuid", "name": "John" },
  "pickup": { "lat": 37.77, "lng": -122.43 },
  "dropoff": { "lat": 37.79, "lng": -122.41 },
  "surge_multiplier": 1.4,
  "fare_estimate": 17.50,
  "final_fare": null,
  "accepted_at": "2026-07-24T10:01:00Z",
  "started_at": "2026-07-24T10:05:00Z",
  "completed_at": null
}
```

### PATCH `/trips/:id/status`

**Request:**
```json
{
  "status": "in_progress"
}
```

**Implementation (optimistic locking):**
```sql
UPDATE trips
SET    status = $1, started_at = NOW(), version = version + 1
WHERE  id = $2 AND version = $3 AND status = 'accepted'
RETURNING id;
```

If no rows returned → `409 Conflict` (concurrent modification detected).

**Response `200`:**
```json
{
  "trip_id": "uuid",
  "status": "in_progress",
  "version": 2
}
```

### GET `/trips/history`

Paginated. Scoped to the authenticated user (rider or driver).

**Query params:** `?limit=20&offset=0&status=completed`

**Response `200`:**
```json
{
  "trips": [ ... ],
  "total": 47,
  "limit": 20,
  "offset": 0
}
```

---

## Kafka Integration

**Consumed topics:**
- `driver.reserved` → CREATE trip record

**Published topics:**

| Topic | Trigger |
|---|---|
| `trip.created` | Trip record inserted in PostgreSQL |
| `trip.accepted` | Driver accepts trip |
| `trip.started` | Trip begins (`in_progress`) |
| `trip.completed` | Trip finished |
| `trip.cancelled` | Trip cancelled |

**Consumer group:** `trip-service-cg`

**Idempotent processing:**

```sql
INSERT INTO trips (id, ride_request_id, ...)
VALUES (...)
ON CONFLICT (ride_request_id) DO NOTHING;
```

The `UNIQUE` constraint on `ride_request_id` ensures reprocessing `driver.reserved` creates at most one trip.

---

## Fare Computation

Final fare computed on trip completion:

```
distance_km = haversine(pickup, dropoff)
duration_min = (completed_at - started_at).minutes

base_fare = 2.50                     // base flag fall
per_km    = 1.25 * distance_km
per_min   = 0.20 * duration_min

raw_fare  = base_fare + per_km + per_min
final_fare = raw_fare * surge_multiplier
```

Minimum fare: $5.00 regardless of distance or duration.

---

## Data Model

```sql
CREATE TABLE trips (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    ride_request_id  UUID UNIQUE REFERENCES ride_requests(id),
    rider_id         UUID REFERENCES riders(id),
    driver_id        UUID REFERENCES drivers(id),
    status           TEXT NOT NULL DEFAULT 'accepted',
    pickup_lat       DOUBLE PRECISION NOT NULL,
    pickup_lng       DOUBLE PRECISION NOT NULL,
    dropoff_lat      DOUBLE PRECISION NOT NULL,
    dropoff_lng      DOUBLE PRECISION NOT NULL,
    surge_multiplier NUMERIC(4,2) NOT NULL,
    base_fare        NUMERIC(10,2),
    final_fare       NUMERIC(10,2),
    version          INTEGER NOT NULL DEFAULT 1,
    requested_at     TIMESTAMPTZ,
    accepted_at      TIMESTAMPTZ,
    started_at       TIMESTAMPTZ,
    completed_at     TIMESTAMPTZ,
    cancelled_at     TIMESTAMPTZ,
    cancel_reason    TEXT,
    metadata         JSONB DEFAULT '{}'
);
```

---

## Prometheus Metrics

```
geodispatch_trips_created_total           Counter
geodispatch_trips_completed_total         Counter
geodispatch_trips_cancelled_total         Counter
geodispatch_trip_state_transition_total{from, to} Counter
geodispatch_trip_optimistic_lock_conflict_total Counter
geodispatch_trip_duration_seconds         Histogram
geodispatch_trip_fare_amount              Histogram
```

---

## Scaling Considerations

- Trip state transitions are infrequent per trip (< 5 per trip lifecycle) — PostgreSQL handles this comfortably.
- Read queries (`GET /trips/history`) should use a **read replica** at scale.
- Partition the `trips` table by `requested_at` range for efficient historical queries beyond 90 days.
- Kafka consumer group parallelism is bounded by partition count of `driver.reserved`.

---

## Failure Scenarios

| Scenario | Behavior |
|---|---|
| Crash after DB insert, before Kafka publish | Trip exists; re-running `driver.reserved` is a no-op (idempotent). Kafka `trip.created` not published; manual recovery required (or replay logic). |
| Concurrent PATCH requests | Optimistic lock conflict detected; loser gets 409 Conflict, must retry |
| PostgreSQL down | Status transitions fail with 503; Kafka events buffered |
| Fare computation overflow | Capped at $500 maximum fare with alert fired |
