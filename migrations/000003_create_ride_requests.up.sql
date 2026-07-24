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
