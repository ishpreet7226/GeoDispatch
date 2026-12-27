package trip

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/yourorg/geodispatch/pkg/auth"
)

type contextKey string

const (
	userIDContextKey   contextKey = "user_id"
	userRoleContextKey contextKey = "user_role"
)

// TokenValidator validates JWTs issued by any GeoDispatch auth service
// (Driver or Rider), which share a signing secret.
type TokenValidator interface {
	ValidateToken(tokenString string) (*auth.Claims, error)
}

// Handler exposes the Trip Service REST API plus an internal endpoint used
// by the Matching Service.
type Handler struct {
	service *Service
	auth    TokenValidator
}

// NewHandler constructs a Handler.
func NewHandler(service *Service, tokenValidator TokenValidator) *Handler {
	return &Handler{service: service, auth: tokenValidator}
}

// Register attaches all Trip Service routes to the given mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /trips/history", h.withAuth(h.handleHistory))
	mux.HandleFunc("GET /trips/{id}", h.withAuth(h.handleGet))
	mux.HandleFunc("PATCH /trips/{id}/status", h.withAuth(h.handleUpdateStatus))
	mux.HandleFunc("POST /internal/trips", h.handleInternalCreate)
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

// handleInternalCreate is called synchronously by the Matching Service
// after it reserves a driver, replacing the driver.reserved Kafka consumer
// described in docs/trip-service.md. It is not routed through the API
// Gateway.
func (h *Handler) handleInternalCreate(w http.ResponseWriter, r *http.Request) {
	var req createTripWireRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body could not be parsed")
		return
	}

	t, err := h.service.CreateTrip(r.Context(), CreateTripRequest(req))
	if err != nil {
		if errors.Is(err, ErrInvalidRequest) {
			writeError(w, http.StatusBadRequest, "invalid_request", "ride_request_id, rider_id, and driver_id are required")
			return
		}
		writeError(w, http.StatusServiceUnavailable, "internal_error", "could not create trip")
		return
	}

	writeJSON(w, http.StatusCreated, tripToJSON(t))
}

func (h *Handler) handleGet(w http.ResponseWriter, r *http.Request) {
	t, err := h.service.GetTrip(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "trip not found")
			return
		}
		writeError(w, http.StatusServiceUnavailable, "internal_error", "could not fetch trip")
		return
	}

	userID, _ := r.Context().Value(userIDContextKey).(string)
	role, _ := r.Context().Value(userRoleContextKey).(string)
	if !(role == "rider" && userID == t.RiderID || role == "driver" && userID == t.DriverID) {
		writeError(w, http.StatusNotFound, "not_found", "trip not found")
		return
	}

	writeJSON(w, http.StatusOK, tripToJSON(t))
}

func (h *Handler) handleUpdateStatus(w http.ResponseWriter, r *http.Request) {
	userID, _ := r.Context().Value(userIDContextKey).(string)
	role, _ := r.Context().Value(userRoleContextKey).(string)

	var req StatusUpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body could not be parsed")
		return
	}

	t, err := h.service.TransitionStatus(r.Context(), r.PathValue("id"), userID, role, req.Status, req.CancelReason)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidRequest):
			writeError(w, http.StatusBadRequest, "invalid_status", "status must be one of: in_progress, completed, cancelled")
		case errors.Is(err, ErrNotFound):
			writeError(w, http.StatusNotFound, "not_found", "trip not found")
		case errors.Is(err, ErrForbidden):
			writeError(w, http.StatusForbidden, "forbidden", "actor is not permitted to perform this transition")
		case errors.Is(err, ErrInvalidTransition):
			writeError(w, http.StatusUnprocessableEntity, "invalid_transition", "trip cannot move to the requested status from its current status")
		case errors.Is(err, ErrConflict):
			writeError(w, http.StatusConflict, "conflict", "trip was modified concurrently; refetch and retry")
		default:
			writeError(w, http.StatusServiceUnavailable, "internal_error", "could not update trip status")
		}
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"trip_id": t.ID,
		"status":  t.Status,
		"version": t.Version,
	})
}

func (h *Handler) handleHistory(w http.ResponseWriter, r *http.Request) {
	userID, _ := r.Context().Value(userIDContextKey).(string)
	role, _ := r.Context().Value(userRoleContextKey).(string)

	limit := 20
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = min(n, 100)
		}
	}
	offset := 0
	if v := r.URL.Query().Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			offset = n
		}
	}
	status := r.URL.Query().Get("status")

	trips, total, err := h.service.ListHistory(r.Context(), userID, role, status, limit, offset)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "internal_error", "could not fetch trip history")
		return
	}

	out := make([]map[string]any, 0, len(trips))
	for _, t := range trips {
		out = append(out, tripToJSON(t))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"trips":  out,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}

// withAuth extracts and validates the Bearer JWT, injecting the user ID and
// role into the request context.
func (h *Handler) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			writeError(w, http.StatusUnauthorized, "unauthorized", "missing or malformed Authorization header")
			return
		}

		claims, err := h.auth.ValidateToken(parts[1])
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid or expired token")
			return
		}

		ctx := context.WithValue(r.Context(), userIDContextKey, claims.UserID)
		ctx = context.WithValue(ctx, userRoleContextKey, claims.Role)
		next(w, r.WithContext(ctx))
	}
}

func tripToJSON(t Trip) map[string]any {
	out := map[string]any{
		"trip_id":          t.ID,
		"ride_request_id":  t.RideRequestID,
		"rider_id":         t.RiderID,
		"driver_id":        t.DriverID,
		"status":           t.Status,
		"pickup":           map[string]float64{"lat": t.PickupLat, "lng": t.PickupLng},
		"dropoff":          map[string]float64{"lat": t.DropoffLat, "lng": t.DropoffLng},
		"surge_multiplier": t.SurgeMultiplier,
		"version":          t.Version,
		"requested_at":     t.RequestedAt,
		"accepted_at":      t.AcceptedAt,
		"started_at":       t.StartedAt,
		"completed_at":     t.CompletedAt,
		"cancelled_at":     t.CancelledAt,
		"base_fare":        t.BaseFare,
		"final_fare":       t.FinalFare,
	}
	if t.CancelReason != nil {
		out["cancel_reason"] = *t.CancelReason
	}
	return out
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"error": code, "message": message})
}
