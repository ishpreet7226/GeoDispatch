CREATE TABLE trip_metrics (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    window_start    TIMESTAMPTZ NOT NULL,
    region_id       TEXT NOT NULL DEFAULT '',
    trips_requested INTEGER NOT NULL DEFAULT 0,
    trips_matched   INTEGER NOT NULL DEFAULT 0,
    trips_completed INTEGER NOT NULL DEFAULT 0,
    trips_cancelled INTEGER NOT NULL DEFAULT 0,
    matching_ms_sum   DOUBLE PRECISION NOT NULL DEFAULT 0,
    matching_ms_count INTEGER NOT NULL DEFAULT 0,
    fare_sum        NUMERIC(12,2) NOT NULL DEFAULT 0,
    fare_count      INTEGER NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ DEFAULT NOW(),
    UNIQUE (window_start, region_id)
);

CREATE INDEX idx_trip_metrics_window ON trip_metrics(window_start DESC);
CREATE INDEX idx_trip_metrics_region ON trip_metrics(region_id, window_start DESC);

CREATE TABLE demand_snapshots (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    region_id     TEXT NOT NULL,
    driver_count  INTEGER NOT NULL DEFAULT 0,
    request_count INTEGER NOT NULL DEFAULT 0,
    snapshot_at   TIMESTAMPTZ NOT NULL,
    UNIQUE (region_id, snapshot_at)
);

CREATE INDEX idx_demand_region_time ON demand_snapshots(region_id, snapshot_at DESC);

CREATE TABLE surge_history (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    region_id        TEXT NOT NULL,
    surge_multiplier NUMERIC(4,2) NOT NULL,
    recorded_at      TIMESTAMPTZ NOT NULL,
    created_at       TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX idx_surge_history_region_time ON surge_history(region_id, recorded_at DESC);

-- Tracks ride.requested timestamps by ride_request_id so matching latency
-- can be computed once the matching driver.reserved event for the same
-- ride_request_id arrives, per docs/analytics-service.md's "Matching
-- Latency" metric.
CREATE TABLE pending_match_starts (
    ride_request_id TEXT PRIMARY KEY,
    region_id       TEXT NOT NULL DEFAULT '',
    requested_at    TIMESTAMPTZ NOT NULL
);
