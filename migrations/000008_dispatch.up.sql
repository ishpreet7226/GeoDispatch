-- Shared safety rules for the compact web app and the Go services.
-- Existing databases with inconsistent active trips must be reconciled first.
CREATE UNIQUE INDEX one_trip_per_driver ON trips(driver_id)
  WHERE status IN ('accepted','in_progress');
CREATE UNIQUE INDEX one_trip_per_rider ON trips(rider_id)
  WHERE status IN ('accepted','in_progress');

UPDATE ride_requests r SET status = t.status FROM trips t
WHERE r.id=t.ride_request_id AND r.status='matched' AND t.status IN ('completed','cancelled');

CREATE UNIQUE INDEX one_request_per_rider ON ride_requests(rider_id)
  WHERE status IN ('pending','matched');

-- A concurrent cancellation or expiry wins if it locks the request first.
CREATE FUNCTION dispatch_sync_trip() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP='INSERT' THEN
    UPDATE ride_requests SET status='matched',
      metadata=metadata || jsonb_build_object('trip_id',NEW.id,'driver_id',NEW.driver_id,'trip_status',NEW.status)
    WHERE id=NEW.ride_request_id AND rider_id=NEW.rider_id AND status='pending'
      AND (expires_at IS NULL OR expires_at>clock_timestamp());
    IF NOT FOUND THEN
      RAISE EXCEPTION 'Request no longer available' USING ERRCODE='P0001';
    END IF;
  ELSE
    UPDATE ride_requests SET
      status=CASE WHEN NEW.status IN ('completed','cancelled') THEN NEW.status ELSE 'matched' END,
      metadata=metadata || jsonb_build_object('trip_status',NEW.status)
    WHERE id=NEW.ride_request_id;
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER sync_trip AFTER INSERT OR UPDATE OF status ON trips
  FOR EACH ROW EXECUTE FUNCTION dispatch_sync_trip();

ALTER TABLE drivers ADD COLUMN stop_id text, ADD COLUMN last_seen timestamptz;
ALTER TABLE ride_requests ADD COLUMN booking_key uuid,
  ADD CONSTRAINT booking_idempotency UNIQUE (rider_id,booking_key);
ALTER TABLE trips ADD COLUMN rating smallint CHECK (rating BETWEEN 1 AND 5);

CREATE TABLE web_sessions (
  token_hash text PRIMARY KEY,
  rider_id uuid REFERENCES riders ON DELETE CASCADE,
  driver_id uuid REFERENCES drivers ON DELETE CASCADE,
  demo_driver_id uuid REFERENCES drivers ON DELETE CASCADE,
  expires_at timestamptz NOT NULL DEFAULT now()+interval '24 hours',
  CHECK ((rider_id IS NULL) <> (driver_id IS NULL)),
  CHECK (demo_driver_id IS NULL OR rider_id IS NOT NULL)
);
CREATE INDEX sessions_expiry ON web_sessions(expires_at);
CREATE TABLE declined_requests (
  request_id uuid REFERENCES ride_requests ON DELETE CASCADE,
  driver_id uuid REFERENCES drivers ON DELETE CASCADE,
  PRIMARY KEY(request_id,driver_id)
);
CREATE INDEX request_queue ON ride_requests(vehicle_type,requested_at) WHERE status='pending';
CREATE INDEX available_fleet ON drivers(vehicle_type,last_seen) WHERE status='online';
CREATE INDEX recent_requests ON ride_requests(rider_id,requested_at DESC);
CREATE INDEX recent_driver_trips ON trips(driver_id,requested_at DESC);
