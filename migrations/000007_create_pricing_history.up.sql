CREATE TABLE IF NOT EXISTS pricing_history (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    region_id     TEXT NOT NULL,
    multiplier    NUMERIC(4,2) NOT NULL,
    driver_count  INTEGER,
    request_count INTEGER,
    computed_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_pricing_region_time
    ON pricing_history(region_id, computed_at DESC);
