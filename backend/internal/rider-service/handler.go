package rider

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type contextKey string

const riderIDContextKey contextKey = "rider_id"

// Handler exposes the Rider Service REST API.
type Handler struct {
	service *Service
}

// NewHandler constructs a Handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// Register attaches all Rider Service routes to the given mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /riders/register", h.handleRegister)
	mux.HandleFunc("POST /riders/login", h.handleLogin)
	mux.HandleFunc("GET /riders/me", h.withAuth(h.handleMe))
	mux.HandleFunc("POST /rides", h.withAuth(h.handleSubmitRide))
	mux.HandleFunc("DELETE /rides/{id}", h.withAuth(h.handleCancelRide))
	mux.HandleFunc("GET /rides/{id}", h.withAuth(h.handleGetRide))
}

func (h *Handler) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req RegisterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body could not be parsed")
		return
	}

	rd, err := h.service.Register(r.Context(), req)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidRequest):
			writeError(w, http.StatusBadRequest, "invalid_request", "name, valid email, and password (min 8 chars) are required")
		case errors.Is(err, ErrDuplicateEmail):
			writeError(w, http.StatusConflict, "duplicate_email", "email already registered")
		default:
			writeError(w, http.StatusServiceUnavailable, "internal_error", "could not register rider")
		}
		return
	}

	writeJSON(w, http.StatusCreated, map[string]string{
		"id":    rd.ID,
		"name":  rd.Name,
		"email": rd.Email,
	})
}

func (h *Handler) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body could not be parsed")
		return
	}

	token, expiresAt, err := h.service.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		if errors.Is(err, ErrInvalidCredentials) {
			writeError(w, http.StatusUnauthorized, "invalid_credentials", "email or password is incorrect")
			return
		}
		writeError(w, http.StatusServiceUnavailable, "internal_error", "could not log in")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"token":      token,
		"expires_at": expiresAt,
	})
}

func (h *Handler) handleMe(w http.ResponseWriter, r *http.Request) {
	riderID, _ := r.Context().Value(riderIDContextKey).(string)

	rd, err := h.service.GetProfile(r.Context(), riderID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "rider not found")
			return
		}
		writeError(w, http.StatusServiceUnavailable, "internal_error", "could not fetch profile")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":         rd.ID,
		"name":       rd.Name,
		"email":      rd.Email,
		"phone":      rd.Phone,
		"created_at": rd.CreatedAt,
	})
}

func (h *Handler) handleSubmitRide(w http.ResponseWriter, r *http.Request) {
	riderID, _ := r.Context().Value(riderIDContextKey).(string)

	var req SubmitRideRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body could not be parsed")
		return
	}

	rr, match, err := h.service.SubmitRideRequest(r.Context(), riderID, req)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidRequest):
			writeError(w, http.StatusBadRequest, "invalid_request", "pickup and dropoff coordinates must be valid (lat: -90..90, lng: -180..180)")
		case errors.Is(err, ErrActiveRequestExists):
			writeError(w, http.StatusUnprocessableEntity, "active_request_exists", "rider already has an active pending ride request")
		case errors.Is(err, ErrMatchingServiceUnavailable):
			writeJSON(w, http.StatusAccepted, map[string]any{
				"ride_request_id": rr.ID,
				"status":          "pending",
				"message":         "ride request accepted; matching is temporarily unavailable, please poll for status",
			})
		default:
			writeError(w, http.StatusServiceUnavailable, "internal_error", "could not submit ride request")
		}
		return
	}

	resp := map[string]any{
		"ride_request_id":  rr.ID,
		"status":           rr.Status,
		"surge_multiplier": rr.SurgeMultiplier,
	}
	if match.Matched {
		resp["driver_id"] = match.DriverID
		resp["eta_seconds"] = match.ETASeconds
		resp["trip_id"] = match.TripID
		resp["trip_status"] = match.TripStatus
		writeJSON(w, http.StatusOK, resp)
		return
	}

	resp["message"] = "no driver available"
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleCancelRide(w http.ResponseWriter, r *http.Request) {
	riderID, _ := r.Context().Value(riderIDContextKey).(string)

	rr, err := h.service.CancelRideRequest(r.Context(), riderID, r.PathValue("id"))
	if err != nil {
		switch {
		case errors.Is(err, ErrRideRequestNotFound), errors.Is(err, ErrNotRideOwner):
			writeError(w, http.StatusNotFound, "not_found", "ride request not found")
		case errors.Is(err, ErrNotCancellable):
			writeError(w, http.StatusUnprocessableEntity, "not_cancellable", "ride request is no longer cancellable")
		default:
			writeError(w, http.StatusServiceUnavailable, "internal_error", "could not cancel ride request")
		}
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"ride_request_id": rr.ID,
		"status":          rr.Status,
	})
}

func (h *Handler) handleGetRide(w http.ResponseWriter, r *http.Request) {
	riderID, _ := r.Context().Value(riderIDContextKey).(string)

	rr, err := h.service.GetRideStatus(r.Context(), riderID, r.PathValue("id"))
	if err != nil {
		switch {
		case errors.Is(err, ErrRideRequestNotFound), errors.Is(err, ErrNotRideOwner):
			writeError(w, http.StatusNotFound, "not_found", "ride request not found")
		default:
			writeError(w, http.StatusServiceUnavailable, "internal_error", "could not fetch ride request")
		}
		return
	}

	resp := map[string]any{
		"ride_request_id": rr.ID,
		"status":          rr.Status,
	}
	if rr.Status == "matched" && rr.Metadata != nil {
		resp["trip"] = rr.Metadata
	}
	writeJSON(w, http.StatusOK, resp)
}

// withAuth extracts and validates the Bearer JWT, injecting the rider ID
// into the request context.
func (h *Handler) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			writeError(w, http.StatusUnauthorized, "unauthorized", "missing or malformed Authorization header")
			return
		}

		claims, err := h.service.auth.ValidateToken(parts[1])
		if err != nil || claims == nil || claims.Role != "rider" {
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid or expired token")
			return
		}

		ctx := context.WithValue(r.Context(), riderIDContextKey, claims.UserID)
		next(w, r.WithContext(ctx))
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"error": code, "message": message})
}
