// Package trip implements the Trip Service: trip state machine,
// PostgreSQL persistence, optimistic locking, and fare computation, per
// docs/trip-service.md.
package trip

import "time"

// Trip is the persisted trip record.
type Trip struct {
	ID              string
	RideRequestID   string
	RiderID         string
	DriverID        string
	Status          string // accepted | in_progress | completed | cancelled
	PickupLat       float64
	PickupLng       float64
	DropoffLat      float64
	DropoffLng      float64
	SurgeMultiplier float64
	BaseFare        *float64
	FinalFare       *float64
	Version         int
	RequestedAt     *time.Time
	AcceptedAt      *time.Time
	StartedAt       *time.Time
	CompletedAt     *time.Time
	CancelledAt     *time.Time
	CancelReason    *string
}

// ValidTransitions enumerates the trip state machine edges documented in
// docs/trip-service.md. A trip is created directly in "accepted" status
// (the Matching Service has already found and reserved a driver), so the
// REST API only ever drives accepted -> in_progress -> completed, with a
// cancel path from either non-terminal state.
var ValidTransitions = map[string]map[string]bool{
	"accepted":    {"in_progress": true, "cancelled": true},
	"in_progress": {"completed": true, "cancelled": true},
}

// CreateTripRequest is the input to Service.CreateTrip, submitted by the
// Matching Service in place of the driver.reserved Kafka event.
type CreateTripRequest struct {
	RideRequestID   string
	RiderID         string
	DriverID        string
	PickupLat       float64
	PickupLng       float64
	DropoffLat      float64
	DropoffLng      float64
	SurgeMultiplier float64
}

// StatusUpdateRequest is the payload for PATCH /trips/:id/status.
type StatusUpdateRequest struct {
	Status       string `json:"status"`
	CancelReason string `json:"cancel_reason,omitempty"`
}
