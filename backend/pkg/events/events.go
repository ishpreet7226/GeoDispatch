// Package events defines the Kafka topic names and event payload shapes
// shared across GeoDispatch services, per docs/kafka.md.
package events

// Topic names, per the Topic Reference table in docs/kafka.md.
const (
	TopicRideRequested        = "ride.requested"
	TopicRideUnmatched        = "ride.unmatched"
	TopicDriverLocationUpdate = "driver.location_updated"
	TopicDriverReserved       = "driver.reserved"
	TopicDriverStatusChanged  = "driver.status_changed"
	TopicTripCreated          = "trip.created"
	TopicTripAccepted         = "trip.accepted"
	TopicTripStarted          = "trip.started"
	TopicTripCompleted        = "trip.completed"
	TopicTripCancelled        = "trip.cancelled"
	TopicPricingUpdated       = "pricing.updated"
)

// AllTopics lists every non-DLQ topic, e.g. for the analytics-service-cg
// consumer group which subscribes to all topics.
var AllTopics = []string{
	TopicRideRequested,
	TopicRideUnmatched,
	TopicDriverLocationUpdate,
	TopicDriverReserved,
	TopicDriverStatusChanged,
	TopicTripCreated,
	TopicTripAccepted,
	TopicTripStarted,
	TopicTripCompleted,
	TopicTripCancelled,
	TopicPricingUpdated,
}

// DLQTopic returns the dead-letter topic name for a source topic.
func DLQTopic(topic string) string {
	return topic + ".dlq"
}

// RideRequestedPayload is published to ride.requested, keyed by rider_id.
type RideRequestedPayload struct {
	RideRequestID   string  `json:"ride_request_id"`
	RiderID         string  `json:"rider_id"`
	PickupLat       float64 `json:"pickup_lat"`
	PickupLng       float64 `json:"pickup_lng"`
	DropoffLat      float64 `json:"dropoff_lat"`
	DropoffLng      float64 `json:"dropoff_lng"`
	VehicleType     string  `json:"vehicle_type"`
	SurgeMultiplier float64 `json:"surge_multiplier"`
	RegionID        string  `json:"region_id,omitempty"`
}

// RideUnmatchedPayload is published to ride.unmatched, keyed by
// ride_request_id.
type RideUnmatchedPayload struct {
	RideRequestID string `json:"ride_request_id"`
	RiderID       string `json:"rider_id"`
	RegionID      string `json:"region_id,omitempty"`
	Reason        string `json:"reason"`
}

// DriverLocationUpdatedPayload is published to driver.location_updated,
// keyed by driver_id.
type DriverLocationUpdatedPayload struct {
	DriverID string  `json:"driver_id"`
	Lat      float64 `json:"lat"`
	Lng      float64 `json:"lng"`
	Heading  int     `json:"heading"`
	SpeedKMH float64 `json:"speed_kmh"`
}

// DriverReservedPayload is published to driver.reserved, keyed by
// driver_id.
type DriverReservedPayload struct {
	DriverID      string  `json:"driver_id"`
	RideRequestID string  `json:"ride_request_id"`
	RiderID       string  `json:"rider_id"`
	TripID        string  `json:"trip_id"`
	DistanceKM    float64 `json:"distance_km"`
	ETASeconds    int     `json:"eta_seconds"`
}

// DriverStatusChangedPayload is published to driver.status_changed, keyed
// by driver_id.
type DriverStatusChangedPayload struct {
	DriverID string `json:"driver_id"`
	Status   string `json:"status"`
}

// TripPayload covers trip.created / trip.accepted / trip.started /
// trip.completed / trip.cancelled, all keyed by trip_id.
type TripPayload struct {
	TripID          string   `json:"trip_id"`
	RideRequestID   string   `json:"ride_request_id"`
	RiderID         string   `json:"rider_id"`
	DriverID        string   `json:"driver_id"`
	Status          string   `json:"status"`
	PickupLat       float64  `json:"pickup_lat"`
	PickupLng       float64  `json:"pickup_lng"`
	DropoffLat      float64  `json:"dropoff_lat"`
	DropoffLng      float64  `json:"dropoff_lng"`
	SurgeMultiplier float64  `json:"surge_multiplier"`
	FinalFare       *float64 `json:"final_fare,omitempty"`
	CancelReason    string   `json:"cancel_reason,omitempty"`
	RegionID        string   `json:"region_id,omitempty"`
}

// PricingUpdatedPayload is published to pricing.updated, keyed by
// region_id.
type PricingUpdatedPayload struct {
	RegionID        string  `json:"region_id"`
	SurgeMultiplier float64 `json:"surge_multiplier"`
}
