# Database Design

> PostgreSQL schema, Redis data structures, and geospatial indexing strategy.

---

## PostgreSQL Schema

### drivers

```sql
CREATE TABLE drivers (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name          TEXT NOT NULL,
    email         TEXT UNIQUE NOT NULL,
    password_hash TEXT NOT NULL,
    phone         TEXT,
    vehicle_type  TEXT NOT NULL DEFAULT 'standard',
    status        TEXT NOT NULL DEFAULT 'offline',
    created_at    TIMESTAMPTZ DEFAULT NOW(),
    updated_at    TIMESTAMPTZ DEFAULT NOW()
);
-- status values: offline | online | reserved | in_trip
```

### riders

```sql
CREATE TABLE riders (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name          TEXT NOT NULL,
    email         TEXT UNIQUE NOT NULL,
    password_hash TEXT NOT NULL,
    phone         TEXT,
    created_at    TIMESTAMPTZ DEFAULT NOW()
);
```

### ride_requests

```sql
CREATE TABLE ride_requests (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    rider_id         UUID REFERENCES riders(id),
    status           TEXT NOT NULL DEFAULT 'pending',
    pickup_lat       DOUBLE PRECISION NOT NULL,
    pickup_lng       DOUBLE PRECISION NOT NULL,
    dropoff_lat      DOUBLE PRECISION NOT NULL,
    dropoff_lng      DOUBLE PRECISION NOT NULL,
    vehicle_type     TEXT DEFAULT 'standard',
    surge_multiplier NUMERIC(4,2),
    region_id        TEXT,
    requested_at     TIMESTAMPTZ DEFAULT NOW(),
    expires_at       TIMESTAMPTZ,
    metadata         JSONB DEFAULT '{}'
);
-- status values: pending | matched | unmatched | cancelled
```

### trips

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
-- status: accepted | in_progress | completed | cancelled
-- version: incremented on every state transition (optimistic locking)
```

### pricing_history

```sql
CREATE TABLE pricing_history (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    region_id     TEXT NOT NULL,
    multiplier    NUMERIC(4,2) NOT NULL,
    driver_count  INTEGER,
    request_count INTEGER,
    computed_at   TIMESTAMPTZ DEFAULT NOW()
);
```

---

## Indexes

```sql
-- trips
CREATE INDEX idx_trips_rider_id        ON trips(rider_id);
CREATE INDEX idx_trips_driver_id       ON trips(driver_id);
CREATE INDEX idx_trips_status          ON trips(status);
CREATE INDEX idx_trips_requested_at    ON trips(requested_at DESC);

-- ride_requests
CREATE INDEX idx_ride_requests_rider   ON ride_requests(rider_id);
CREATE INDEX idx_ride_requests_status  ON ride_requests(status);
CREATE INDEX idx_ride_requests_region  ON ride_requests(region_id);

-- pricing_history
CREATE INDEX idx_pricing_region_time   ON pricing_history(region_id, computed_at DESC);

-- drivers
CREATE INDEX idx_drivers_status        ON drivers(status);
CREATE INDEX idx_drivers_email         ON drivers(email);
```

---

## Entity Relationship Diagram

```mermaid
erDiagram
    RIDERS {
        uuid   id          PK
        text   name
        text   email
        text   password_hash
        text   phone
        ts     created_at
    }

    DRIVERS {
        uuid   id          PK
        text   name
        text   email
        text   password_hash
        text   vehicle_type
        text   status
        ts     created_at
    }

    RIDE_REQUESTS {
        uuid    id               PK
        uuid    rider_id         FK
        text    status
        float   pickup_lat
        float   pickup_lng
        float   dropoff_lat
        float   dropoff_lng
        numeric surge_multiplier
        text    region_id
        ts      requested_at
    }

    TRIPS {
        uuid    id               PK
        uuid    ride_request_id  FK
        uuid    rider_id         FK
        uuid    driver_id        FK
        text    status
        numeric surge_multiplier
        numeric base_fare
        numeric final_fare
        int     version
        ts      requested_at
        ts      completed_at
    }

    PRICING_HISTORY {
        uuid    id           PK
        text    region_id
        numeric multiplier
        int     driver_count
        int     request_count
        ts      computed_at
    }

    RIDERS        ||--o{ RIDE_REQUESTS : "places"
    RIDERS        ||--o{ TRIPS         : "takes"
    DRIVERS       ||--o{ TRIPS         : "serves"
    RIDE_REQUESTS ||--o| TRIPS         : "becomes"
```

---

## Redis Data Structures

| Key Pattern | Type | TTL | Purpose |
|---|---|---|---|
| `drivers:geo` | Sorted Set (GEO) | — (entries expire individually) | Live geospatial driver index |
| `driver:<id>` | Hash | 60s (refreshed on heartbeat) | Status, lat/lng, last_seen, trip_id |
| `driver:<id>:lock` | String | 10s | Distributed reservation mutex |
| `pricing:surge:<region>` | String | 60s | Cached surge multiplier |
| `region:drivers:<region>` | Set | 30s | Driver IDs in a Geohash region |
| `region:requests:<region>` | Sorted Set | — (entries have score=timestamp) | Rolling request demand window |
| `notify:<user_id>` | Pub/Sub Channel | — | Notification routing channel |

### Redis Hash: `driver:<id>`

```
driver:abc123
  status     → "online"
  lat        → "37.7749"
  lng        → "-122.4194"
  last_seen  → "1721820000"
  trip_id    → ""
  vehicle    → "standard"
```

### Redis GEO: `drivers:geo`

Underlying sorted set. Score = 52-bit Geohash of lat/lng.

```
GEOADD drivers:geo -122.4194 37.7749 "driver-abc123"
GEORADIUS drivers:geo -122.43 37.77 2 km WITHCOORD WITHDIST ASC COUNT 10
```

Accuracy: ~0.6mm at equator (more than sufficient for dispatch purposes).

---

## Geospatial Indexing Strategy

### Real-Time Matching (Redis GEO)

- Primary index for live driver lookup.
- O(N + log M) where N = COUNT limit (10), M = sorted set size.
- Updated on every driver location heartbeat (every 2 seconds per driver).
- Entries removed when driver goes offline or Redis TTL expires.

### Surge Pricing Region Assignment (Geohash-5)

- Every ride request computes: `region_id = geohash(pickup_lat, pickup_lng)[:5]`
- Geohash-5 cells are ~5km × 5km — city-block granularity.
- ~32,768 possible cells worldwide — manageable Redis key space.
- Adjacent cells smoothed (3×3 neighborhood average) to prevent pricing cliffs at cell boundaries.

### Historical Analytics (PostGIS — future)

- `GEOGRAPHY` columns on trips table with GIST index.
- Used for queries like "trips starting in zone X last week."
- Not used for real-time matching (latency too high).

---

## Migration Files

All schema changes are managed with `golang-migrate`. File naming: `{version}_{description}.{up|down}.sql`.

```
migrations/
  000001_create_drivers.up.sql
  000001_create_drivers.down.sql
  000002_create_riders.up.sql
  000002_create_riders.down.sql
  000003_create_ride_requests.up.sql
  000003_create_ride_requests.down.sql
  000004_create_trips.up.sql
  000004_create_trips.down.sql
  000005_create_pricing_history.up.sql
  000005_create_pricing_history.down.sql
  000006_create_indexes.up.sql
  000006_create_indexes.down.sql
```

Run migrations:
```bash
./scripts/migrate.sh up    # apply all pending
./scripts/migrate.sh down  # rollback one step
```
