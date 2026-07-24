package rider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// ErrMatchingServiceUnavailable is returned when the Matching Service
// cannot be reached or returns an unexpected status.
var ErrMatchingServiceUnavailable = errors.New("matching service unavailable")

// MatchRequest is the input to a synchronous match attempt.
type MatchRequest struct {
	RideRequestID   string
	RiderID         string
	PickupLat       float64
	PickupLng       float64
	DropoffLat      float64
	DropoffLng      float64
	VehicleType     string
	SurgeMultiplier float64
}

// MatchResponse is the outcome of a match attempt.
type MatchResponse struct {
	Matched    bool
	DriverID   string
	DistanceKM float64
	ETASeconds int
	TripID     string
	TripStatus string
}

// MatchingClient finds and reserves a driver for a ride request. This
// replaces the ride.requested Kafka publish described in
// docs/rider-service.md with a synchronous call, per docs/architecture.md's
// optional sync path (Rider Service -> Matching Service).
type MatchingClient interface {
	Match(ctx context.Context, req MatchRequest) (MatchResponse, error)
}

// HTTPMatchingClient implements MatchingClient over the Matching Service's
// internal REST endpoint.
type HTTPMatchingClient struct {
	baseURL string
	client  *http.Client
}

// NewHTTPMatchingClient returns an HTTPMatchingClient targeting baseURL
// (e.g. "http://localhost:8083"). The timeout should comfortably exceed the
// Matching Service's worst-case retry budget (initial radius search plus
// MaxRetries expansions).
func NewHTTPMatchingClient(baseURL string, timeout time.Duration) *HTTPMatchingClient {
	return &HTTPMatchingClient{baseURL: baseURL, client: &http.Client{Timeout: timeout}}
}

type matchWireRequest struct {
	RideRequestID   string  `json:"ride_request_id"`
	RiderID         string  `json:"rider_id"`
	PickupLat       float64 `json:"pickup_lat"`
	PickupLng       float64 `json:"pickup_lng"`
	DropoffLat      float64 `json:"dropoff_lat"`
	DropoffLng      float64 `json:"dropoff_lng"`
	VehicleType     string  `json:"vehicle_type"`
	SurgeMultiplier float64 `json:"surge_multiplier"`
}

type matchWireResponse struct {
	Status     string  `json:"status"`
	DriverID   string  `json:"driver_id"`
	DistanceKM float64 `json:"distance_km"`
	ETASeconds int     `json:"eta_seconds"`
	TripID     string  `json:"trip_id"`
	TripStatus string  `json:"trip_status"`
}

// Match calls POST /internal/match on the Matching Service.
func (c *HTTPMatchingClient) Match(ctx context.Context, req MatchRequest) (MatchResponse, error) {
	body, err := json.Marshal(matchWireRequest(req))
	if err != nil {
		return MatchResponse{}, fmt.Errorf("marshal match request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/internal/match", bytes.NewReader(body))
	if err != nil {
		return MatchResponse{}, fmt.Errorf("build match request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(httpReq)
	if err != nil {
		return MatchResponse{}, fmt.Errorf("%w: %v", ErrMatchingServiceUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return MatchResponse{}, fmt.Errorf("%w: status %d", ErrMatchingServiceUnavailable, resp.StatusCode)
	}

	var wire matchWireResponse
	if err := json.NewDecoder(resp.Body).Decode(&wire); err != nil {
		return MatchResponse{}, fmt.Errorf("decode match response: %w", err)
	}

	return MatchResponse{
		Matched:    wire.Status == "matched",
		DriverID:   wire.DriverID,
		DistanceKM: wire.DistanceKM,
		ETASeconds: wire.ETASeconds,
		TripID:     wire.TripID,
		TripStatus: wire.TripStatus,
	}, nil
}
