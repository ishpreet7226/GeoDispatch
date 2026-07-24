package matching

import (
	"encoding/json"
	"errors"
	"net/http"
)

// Handler exposes the Matching Service's internal HTTP API. This endpoint
// is not routed through the API Gateway; it is called synchronously by the
// Rider Service in place of the ride.requested Kafka event.
type Handler struct {
	service *Service
}

// NewHandler constructs a Handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// Register attaches the Matching Service routes to the given mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /internal/match", h.handleMatch)
}

type matchRequest struct {
	RideRequestID   string  `json:"ride_request_id"`
	RiderID         string  `json:"rider_id"`
	PickupLat       float64 `json:"pickup_lat"`
	PickupLng       float64 `json:"pickup_lng"`
	DropoffLat      float64 `json:"dropoff_lat"`
	DropoffLng      float64 `json:"dropoff_lng"`
	VehicleType     string  `json:"vehicle_type"`
	SurgeMultiplier float64 `json:"surge_multiplier"`
}

func (h *Handler) handleMatch(w http.ResponseWriter, r *http.Request) {
	var req matchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body could not be parsed")
		return
	}

	result, err := h.service.FindAndReserveDriver(r.Context(), RideRequest(req))
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidRequest):
			writeError(w, http.StatusBadRequest, "invalid_request", "ride_request_id, rider_id, and valid pickup coordinates are required")
		case errors.Is(err, ErrNoDriverAvailable):
			writeJSON(w, http.StatusOK, map[string]string{"status": "unmatched"})
		default:
			writeError(w, http.StatusServiceUnavailable, "internal_error", "could not complete matching")
		}
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "matched",
		"driver_id":   result.DriverID,
		"distance_km": result.DistanceKM,
		"eta_seconds": result.ETASeconds,
		"trip_id":     result.Trip.ID,
		"trip_status": result.Trip.Status,
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"error": code, "message": message})
}
