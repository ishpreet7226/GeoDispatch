package driver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type contextKey string

const driverIDContextKey contextKey = "driver_id"

// Handler exposes the Driver Service REST API.
type Handler struct {
	service *Service
}

// NewHandler constructs a Handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// Register attaches all Driver Service routes to the given mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /drivers/register", h.handleRegister)
	mux.HandleFunc("POST /drivers/login", h.handleLogin)
	mux.HandleFunc("PATCH /drivers/availability", h.withAuth(h.handleAvailability))
	mux.HandleFunc("GET /drivers/me", h.withAuth(h.handleMe))
}

func (h *Handler) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req RegisterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body could not be parsed")
		return
	}

	d, err := h.service.Register(r.Context(), req)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidRequest):
			writeError(w, http.StatusBadRequest, "invalid_request", "name, valid email, and password (min 8 chars) are required")
		case errors.Is(err, ErrDuplicateEmail):
			writeError(w, http.StatusConflict, "duplicate_email", "email already registered")
		default:
			writeError(w, http.StatusServiceUnavailable, "internal_error", "could not register driver")
		}
		return
	}

	writeJSON(w, http.StatusCreated, map[string]string{
		"id":    d.ID,
		"name":  d.Name,
		"email": d.Email,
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

func (h *Handler) handleAvailability(w http.ResponseWriter, r *http.Request) {
	driverID, _ := r.Context().Value(driverIDContextKey).(string)

	var req AvailabilityRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body could not be parsed")
		return
	}

	if err := h.service.ToggleAvailability(r.Context(), driverID, req.Status); err != nil {
		switch {
		case errors.Is(err, ErrInvalidStatus):
			writeError(w, http.StatusBadRequest, "invalid_status", "status must be one of: online, offline, reserved, in_trip")
		case errors.Is(err, ErrNotFound):
			writeError(w, http.StatusNotFound, "not_found", "driver not found")
		default:
			writeError(w, http.StatusServiceUnavailable, "internal_error", "could not update availability")
		}
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"driver_id": driverID,
		"status":    req.Status,
	})
}

func (h *Handler) handleMe(w http.ResponseWriter, r *http.Request) {
	driverID, _ := r.Context().Value(driverIDContextKey).(string)

	d, err := h.service.GetProfile(r.Context(), driverID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "driver not found")
			return
		}
		writeError(w, http.StatusServiceUnavailable, "internal_error", "could not fetch profile")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":           d.ID,
		"name":         d.Name,
		"email":        d.Email,
		"phone":        d.Phone,
		"vehicle_type": d.VehicleType,
		"status":       d.Status,
		"created_at":   d.CreatedAt,
	})
}

// withAuth extracts and validates the Bearer JWT, injecting the driver ID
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
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid or expired token")
			return
		}

		ctx := context.WithValue(r.Context(), driverIDContextKey, claims.UserID)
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
