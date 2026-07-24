// Package rider implements the Rider Service: registration, login, and
// profile management.
package rider

import "time"

// Rider is the persisted rider record.
type Rider struct {
	ID           string
	Name         string
	Email        string
	PasswordHash string
	Phone        string
	CreatedAt    time.Time
}

// RegisterRequest is the payload for POST /riders/register.
type RegisterRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Phone    string `json:"phone"`
}

// LoginRequest is the payload for POST /riders/login.
type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// RideRequest is a persisted ride request.
type RideRequest struct {
	ID              string
	RiderID         string
	Status          string // pending | matched | unmatched | cancelled
	PickupLat       float64
	PickupLng       float64
	DropoffLat      float64
	DropoffLng      float64
	VehicleType     string
	SurgeMultiplier float64
	RequestedAt     time.Time
	// Metadata carries the match outcome (driver_id, trip_id, eta_seconds)
	// once the ride is matched, so GET /rides/:id can be served without a
	// round trip to the Trip Service.
	Metadata map[string]any
}

// SubmitRideRequest is the payload for POST /rides.
type SubmitRideRequest struct {
	PickupLat   float64 `json:"pickup_lat"`
	PickupLng   float64 `json:"pickup_lng"`
	DropoffLat  float64 `json:"dropoff_lat"`
	DropoffLng  float64 `json:"dropoff_lng"`
	VehicleType string  `json:"vehicle_type"`
}
