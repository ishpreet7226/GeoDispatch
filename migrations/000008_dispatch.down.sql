DROP INDEX recent_driver_trips, recent_requests, available_fleet, request_queue;
DROP TABLE declined_requests, web_sessions;
ALTER TABLE trips DROP COLUMN rating;
ALTER TABLE ride_requests DROP COLUMN booking_key;
ALTER TABLE drivers DROP COLUMN last_seen, DROP COLUMN stop_id;
DROP TRIGGER sync_trip ON trips;
DROP FUNCTION dispatch_sync_trip();
DROP INDEX one_request_per_rider, one_trip_per_rider, one_trip_per_driver;
