// Package matching implements the Matching Service: geospatial driver
// search, distributed lock reservation, and expanding-radius retry, per
// docs/matching-service.md.
package matching

// RideRequest is the input to a match attempt.
type RideRequest struct {
	RideRequestID   string
	RiderID         string
	PickupLat       float64
	PickupLng       float64
	DropoffLat      float64
	DropoffLng      float64
	VehicleType     string
	SurgeMultiplier float64
}

// Candidate is a driver returned by a geospatial search, nearest first.
type Candidate struct {
	Vehicle    string
	DriverID   string
	DistanceKM float64
}

// Trip is the subset of trip-service data the Matching Service needs to
// report back to its caller.
type Trip struct {
	ID     string
	Status string
}

// MatchResult is the outcome of a successful match.
type MatchResult struct {
	DriverID   string
	DistanceKM float64
	ETASeconds int
	Trip       Trip
}
