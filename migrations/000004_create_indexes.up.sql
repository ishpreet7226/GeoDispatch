CREATE INDEX idx_ride_requests_rider   ON ride_requests(rider_id);
CREATE INDEX idx_ride_requests_status  ON ride_requests(status);
CREATE INDEX idx_ride_requests_region  ON ride_requests(region_id);

CREATE INDEX idx_drivers_status        ON drivers(status);
CREATE INDEX idx_drivers_email         ON drivers(email);
