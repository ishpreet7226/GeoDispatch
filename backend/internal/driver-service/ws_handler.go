package driver

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	// Driver clients are native/mobile apps, not browsers subject to CORS,
	// so origin checks add no security value here.
	CheckOrigin: func(r *http.Request) bool { return true },
}

// WSHandler upgrades and manages driver WebSocket connections.
type WSHandler struct {
	service *Service
	hub     *Hub
	log     *slog.Logger
}

// NewWSHandler constructs a WSHandler backed by the given service and hub.
func NewWSHandler(service *Service, hub *Hub, log *slog.Logger) *WSHandler {
	return &WSHandler{service: service, hub: hub, log: log}
}

// Register attaches the /ws/driver route to the given mux.
func (h *WSHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /ws/driver", h.handleUpgrade)
}

func (h *WSHandler) handleUpgrade(w http.ResponseWriter, r *http.Request) {
	authHeader := r.Header.Get("Authorization")
	parts := strings.SplitN(authHeader, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing or malformed Authorization header")
		return
	}

	claims, err := h.service.auth.ValidateToken(parts[1])
	if err != nil || claims == nil || claims.Role != "driver" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "invalid or expired token")
		return
	}
	driverID := claims.UserID

	vehicle := ""
	if d, err := h.service.GetProfile(r.Context(), driverID); err == nil {
		vehicle = d.VehicleType
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		h.log.Error("websocket upgrade failed", "driver_id", driverID, "error", err)
		return
	}

	client := newClient(h.hub, conn, h.service, h.log, driverID, vehicle)
	client.run()
}
