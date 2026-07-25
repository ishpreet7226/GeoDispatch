// Package notification implements the Notification Service: Kafka-to-
// WebSocket fan-out with multi-instance routing via Redis Pub/Sub, per
// docs/notification-service.md.
package notification

import "time"

// outbound is the message shape pushed to every connected client, per
// docs/notification-service.md's "Event Message Format".
type outbound struct {
	Event         string    `json:"event"`
	TripID        string    `json:"trip_id,omitempty"`
	RideRequestID string    `json:"ride_request_id,omitempty"`
	Timestamp     time.Time `json:"timestamp"`
	Payload       any       `json:"payload"`
}

type tripCreatedDriverPayload struct {
	RiderID      string  `json:"rider_id"`
	PickupLat    float64 `json:"pickup_lat"`
	PickupLng    float64 `json:"pickup_lng"`
	DropoffLat   float64 `json:"dropoff_lat"`
	DropoffLng   float64 `json:"dropoff_lng"`
	FareEstimate float64 `json:"fare_estimate"`
	Surge        float64 `json:"surge"`
}

type tripCreatedRiderPayload struct {
	DriverID     string  `json:"driver_id"`
	FareEstimate float64 `json:"fare_estimate"`
}

type tripStatusPayload struct {
	Status    string   `json:"status"`
	FinalFare *float64 `json:"final_fare,omitempty"`
}

type rideUnmatchedPayload struct {
	Message string `json:"message"`
}
