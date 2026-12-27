package notification

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/gorilla/websocket"

	"github.com/yourorg/geodispatch/pkg/auth"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

// TokenValidator validates JWTs issued by any GeoDispatch auth service
// (Rider or Driver), which share a signing secret.
type TokenValidator interface {
	ValidateToken(tokenString string) (*auth.Claims, error)
}

// WSHandler upgrades and manages rider/driver WebSocket connections, per
// docs/notification-service.md's "WebSocket Client Endpoints".
type WSHandler struct {
	hub  *Hub
	auth TokenValidator
	log  *slog.Logger
}

// NewWSHandler constructs a WSHandler.
func NewWSHandler(hub *Hub, tokenValidator TokenValidator, log *slog.Logger) *WSHandler {
	return &WSHandler{hub: hub, auth: tokenValidator, log: log}
}

// Register attaches /ws/rider and /ws/driver to the given mux.
func (h *WSHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /ws/rider", h.handleUpgrade)
	mux.HandleFunc("GET /ws/driver", h.handleUpgrade)
}

func (h *WSHandler) handleUpgrade(w http.ResponseWriter, r *http.Request) {
	authHeader := r.Header.Get("Authorization")
	parts := strings.SplitN(authHeader, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		http.Error(w, "missing or malformed Authorization header", http.StatusUnauthorized)
		return
	}

	claims, err := h.auth.ValidateToken(parts[1])
	if err != nil || claims == nil || r.URL.Path != "/ws/"+claims.Role {
		http.Error(w, "invalid or expired token", http.StatusUnauthorized)
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		h.log.Error("websocket upgrade failed", "user_id", claims.UserID, "error", err)
		return
	}

	client := newClient(h.hub, conn, h.log, claims.UserID)
	client.run()
}
