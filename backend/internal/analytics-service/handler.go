package analytics

import (
	"encoding/json"
	"net/http"
	"time"
)

// Handler exposes the Analytics Service REST API, per
// docs/analytics-service.md.
type Handler struct {
	service *Service
}

// NewHandler constructs a Handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// Register attaches all Analytics Service routes to the given mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /analytics/summary", h.handleSummary)
	mux.HandleFunc("GET /analytics/regions/{id}/surge-history", h.handleSurgeHistory)
	mux.HandleFunc("GET /analytics/matching-latency", h.handleMatchingLatency)
	mux.HandleFunc("GET /analytics/trips/volume", h.handleTripVolume)
}

const defaultPeriod = 24 * time.Hour

func (h *Handler) handleSummary(w http.ResponseWriter, r *http.Request) {
	s, err := h.service.Summary(r.Context(), defaultPeriod)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s)
}

func (h *Handler) handleSurgeHistory(w http.ResponseWriter, r *http.Request) {
	regionID := r.PathValue("id")
	if regionID == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "region id is required")
		return
	}
	history, err := h.service.SurgeHistory(r.Context(), regionID, defaultPeriod)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"region_id": regionID, "history": history})
}

func (h *Handler) handleMatchingLatency(w http.ResponseWriter, r *http.Request) {
	latency, err := h.service.MatchingLatency(r.Context(), defaultPeriod)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, latency)
}

func (h *Handler) handleTripVolume(w http.ResponseWriter, r *http.Request) {
	volume, err := h.service.TripVolume(r.Context(), defaultPeriod)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"points": volume})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"error": code, "message": message})
}
