package matching

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// ErrTripServiceUnavailable is returned when the Trip Service cannot be
// reached or returns an unexpected status.
var ErrTripServiceUnavailable = errors.New("trip service unavailable")

// CreateTripRequest is the payload sent to Trip Service's internal trip
// creation endpoint, replacing the Kafka driver.reserved event described in
// docs/trip-service.md.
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

// TripClient creates trip records via the Trip Service.
type TripClient interface {
	CreateTrip(ctx context.Context, req CreateTripRequest) (Trip, error)
}

// HTTPTripClient implements TripClient over the Trip Service's internal
// REST endpoint.
type HTTPTripClient struct {
	baseURL string
	client  *http.Client
}

// NewHTTPTripClient returns an HTTPTripClient targeting baseURL (e.g.
// "http://localhost:8085").
func NewHTTPTripClient(baseURL string, timeout time.Duration) *HTTPTripClient {
	return &HTTPTripClient{
		baseURL: baseURL,
		client:  &http.Client{Timeout: timeout},
	}
}

type createTripWireRequest struct {
	RideRequestID   string  `json:"ride_request_id"`
	RiderID         string  `json:"rider_id"`
	DriverID        string  `json:"driver_id"`
	PickupLat       float64 `json:"pickup_lat"`
	PickupLng       float64 `json:"pickup_lng"`
	DropoffLat      float64 `json:"dropoff_lat"`
	DropoffLng      float64 `json:"dropoff_lng"`
	SurgeMultiplier float64 `json:"surge_multiplier"`
}

type createTripWireResponse struct {
	TripID string `json:"trip_id"`
	Status string `json:"status"`
}

// CreateTrip calls POST /internal/trips on the Trip Service. Per
// docs/trip-service.md the insert is idempotent (ON CONFLICT DO NOTHING on
// ride_request_id), so retried calls for the same ride request are safe.
func (c *HTTPTripClient) CreateTrip(ctx context.Context, req CreateTripRequest) (Trip, error) {
	body, err := json.Marshal(createTripWireRequest(req))
	if err != nil {
		return Trip{}, fmt.Errorf("marshal create trip request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/internal/trips", bytes.NewReader(body))
	if err != nil {
		return Trip{}, fmt.Errorf("build create trip request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(httpReq)
	if err != nil {
		return Trip{}, fmt.Errorf("%w: %v", ErrTripServiceUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return Trip{}, fmt.Errorf("%w: status %d", ErrTripServiceUnavailable, resp.StatusCode)
	}

	var wire createTripWireResponse
	if err := json.NewDecoder(resp.Body).Decode(&wire); err != nil {
		return Trip{}, fmt.Errorf("decode create trip response: %w", err)
	}
	return Trip{ID: wire.TripID, Status: wire.Status}, nil
}
