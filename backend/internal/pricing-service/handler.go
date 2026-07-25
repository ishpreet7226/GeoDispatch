package pricing

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// Handler exposes the Pricing Service HTTP API.
type Handler struct {
	service *Service
	metrics *Metrics
}

// NewHandler constructs a Handler.
func NewHandler(svc *Service, m *Metrics) *Handler {
	return &Handler{service: svc, metrics: m}
}

// Register attaches Pricing Service routes to the mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /pricing/surge/", h.handleGetSurge)
	mux.HandleFunc("GET /pricing/surge", h.handleGetSurgeDefault)
}

// handleGetSurge handles GET /pricing/surge/{region_id}.
func (h *Handler) handleGetSurge(w http.ResponseWriter, r *http.Request) {
	// Extract region_id from path: /pricing/surge/{region_id}
	regionID := strings.TrimPrefix(r.URL.Path, "/pricing/surge/")
	if regionID == "" {
		regionID = r.URL.Query().Get("region_id")
	}
	if regionID == "" {
		regionID = "default"
	}
	h.respondSurge(w, r, regionID)
}

// handleGetSurgeDefault handles GET /pricing/surge?region_id=...
func (h *Handler) handleGetSurgeDefault(w http.ResponseWriter, r *http.Request) {
	regionID := r.URL.Query().Get("region_id")
	if regionID == "" {
		regionID = "default"
	}
	h.respondSurge(w, r, regionID)
}

func (h *Handler) respondSurge(w http.ResponseWriter, r *http.Request, regionID string) {
	start := time.Now()
	result := h.service.GetSurgeMultiplier(r.Context(), regionID)
	elapsed := time.Since(start).Seconds()

	h.metrics.grpcDurationSeconds.Observe(elapsed)
	h.metrics.grpcRequestsTotal.WithLabelValues("ok").Inc()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"region_id":   result.RegionID,
		"multiplier":  result.Multiplier,
		"is_cached":   result.IsCached,
		"computed_at": result.ComputedAt.Unix(),
	})
}
