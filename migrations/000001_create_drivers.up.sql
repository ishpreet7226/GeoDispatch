CREATE EXTENSION IF NOT EXISTS pgcrypto;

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
