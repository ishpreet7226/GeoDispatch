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
    surge_multiplier NUMERIC(4,2) NOT NULL DEFAULT 1.0,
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

CREATE INDEX idx_trips_rider_id     ON trips(rider_id);
CREATE INDEX idx_trips_driver_id    ON trips(driver_id);
CREATE INDEX idx_trips_status       ON trips(status);
CREATE INDEX idx_trips_requested_at ON trips(requested_at DESC);
