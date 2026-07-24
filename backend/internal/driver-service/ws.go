package driver

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	// writeWait is the deadline for a single WebSocket write.
	writeWait = 10 * time.Second
	// pongWait is how long the client has to reply to a ping before the
	// server considers it unresponsive.
	pongWait = 10 * time.Second
	// pingPeriod is how often the server sends an application-level ping.
	pingPeriod = 15 * time.Second
	// heartbeatTimeout is the max time since the last pong before a
	// connection is closed as unresponsive.
	heartbeatTimeout = pingPeriod + pongWait
	// maxMessageSize caps incoming message size to prevent memory exhaustion.
	maxMessageSize = 64 * 1024
	// sendBufferSize is the capacity of a client's outbound message buffer.
	sendBufferSize = 100
	// rateLimitPerMinute caps inbound messages per connection.
	rateLimitPerMinute = 60
)

// wsInbound is the shape of any client -> server WebSocket message.
type wsInbound struct {
	Type      string  `json:"type"`
	Lat       float64 `json:"lat"`
	Lng       float64 `json:"lng"`
	Heading   int     `json:"heading"`
	SpeedKMH  float64 `json:"speed_kmh"`
	Timestamp string  `json:"timestamp"`
	Status    string  `json:"status"`
}

// wsOutbound is the shape of any server -> client WebSocket message.
type wsOutbound struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp,omitempty"`
	TripID    string `json:"trip_id,omitempty"`
	Payload   any    `json:"payload,omitempty"`
}

// Hub tracks connected driver WebSocket clients so messages can be routed
// to a specific driver from elsewhere in the process (e.g. trip
// assignment, once ride matching is implemented).
type Hub struct {
	mu      sync.RWMutex
	clients map[string]*Client
	metrics *WSMetrics
}

// NewHub returns an empty Hub reporting through the given metrics.
func NewHub(m *WSMetrics) *Hub {
	return &Hub{clients: make(map[string]*Client), metrics: m}
}

func (h *Hub) register(c *Client) {
	h.mu.Lock()
	h.clients[c.driverID] = c
	h.mu.Unlock()
	h.metrics.activeConnections.Set(float64(h.Count()))
}

func (h *Hub) unregister(c *Client) {
	h.mu.Lock()
	if existing, ok := h.clients[c.driverID]; ok && existing == c {
		delete(h.clients, c.driverID)
	}
	h.mu.Unlock()
	h.metrics.activeConnections.Set(float64(h.Count()))
}

// Count returns the number of currently connected clients.
func (h *Hub) Count() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

// Send delivers a message to a connected driver's outbound buffer. It
// returns false if the driver is not connected or its buffer is full.
func (h *Hub) Send(driverID string, message []byte) bool {
	h.mu.RLock()
	c, ok := h.clients[driverID]
	h.mu.RUnlock()
	if !ok {
		return false
	}
	select {
	case c.send <- message:
		return true
	default:
		return false
	}
}

// Client represents a single authenticated driver WebSocket connection. Per
// docs/websocket.md it runs three goroutines: readPump, writePump, and
// pingLoop.
type Client struct {
	hub      *Hub
	conn     *websocket.Conn
	service  *Service
	log      *slog.Logger
	send     chan []byte
	driverID string
	vehicle  string

	closeOnce sync.Once
	closed    chan struct{}

	mu       sync.Mutex
	lastPong time.Time

	rateMu     sync.Mutex
	rateWindow time.Time
	rateCount  int
}

func newClient(hub *Hub, conn *websocket.Conn, service *Service, log *slog.Logger, driverID, vehicle string) *Client {
	return &Client{
		hub:      hub,
		conn:     conn,
		service:  service,
		log:      log,
		send:     make(chan []byte, sendBufferSize),
		driverID: driverID,
		vehicle:  vehicle,
		closed:   make(chan struct{}),
		lastPong: time.Now(),
	}
}

// run starts the read, write, and ping goroutines and blocks until the
// connection closes, performing cleanup on exit.
func (c *Client) run() {
	c.hub.register(c)

	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); c.writePump() }()
	go func() { defer wg.Done(); c.readPump() }()
	go func() { defer wg.Done(); c.pingLoop() }()
	wg.Wait()

	c.hub.unregister(c)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.service.MarkDisconnected(ctx, c.driverID); err != nil {
		c.log.Error("mark disconnected failed", "driver_id", c.driverID, "error", err)
	}
}

// close closes the shared stop channel and the underlying connection
// exactly once, unblocking all three goroutines.
func (c *Client) close() {
	c.closeOnce.Do(func() {
		close(c.closed)
		_ = c.conn.Close()
	})
}

// readPump reads incoming messages, applies rate limiting and validation,
// and dispatches them. It exits (triggering cleanup via close) on any read
// error, malformed frame, or rate-limit breach.
func (c *Client) readPump() {
	defer c.close()

	c.conn.SetReadLimit(maxMessageSize)

	for {
		_, raw, err := c.conn.ReadMessage()
		if err != nil {
			return
		}

		if !c.allowMessage() {
			c.log.Warn("driver exceeded message rate limit", "driver_id", c.driverID)
			return
		}
		c.hub.metrics.messagesReceived.Inc()

		var msg wsInbound
		if err := json.Unmarshal(raw, &msg); err != nil {
			continue
		}

		switch msg.Type {
		case "location":
			c.handleLocation(msg)
		case "availability":
			c.handleAvailability(msg)
		case "pong":
			c.mu.Lock()
			c.lastPong = time.Now()
			c.mu.Unlock()
		}
	}
}

func (c *Client) handleLocation(msg wsInbound) {
	ts := time.Now()
	if parsed, err := time.Parse(time.RFC3339, msg.Timestamp); err == nil {
		ts = parsed
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	start := time.Now()
	err := c.service.RecordLocation(ctx, LocationUpdate{
		DriverID:  c.driverID,
		Lat:       msg.Lat,
		Lng:       msg.Lng,
		Heading:   msg.Heading,
		SpeedKMH:  msg.SpeedKMH,
		Vehicle:   c.vehicle,
		Timestamp: ts,
	})
	c.hub.metrics.geoAddDuration.Observe(time.Since(start).Seconds())
	if err != nil {
		c.log.Error("record location failed", "driver_id", c.driverID, "error", err)
		return
	}
	c.hub.metrics.locationUpdates.Inc()
}

func (c *Client) handleAvailability(msg wsInbound) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := c.service.ToggleAvailability(ctx, c.driverID, msg.Status); err != nil {
		c.log.Error("toggle availability failed", "driver_id", c.driverID, "error", err)
	}
}

// allowMessage enforces a sliding one-minute rate limit per connection.
func (c *Client) allowMessage() bool {
	c.rateMu.Lock()
	defer c.rateMu.Unlock()

	now := time.Now()
	if now.Sub(c.rateWindow) > time.Minute {
		c.rateWindow = now
		c.rateCount = 0
	}
	c.rateCount++
	return c.rateCount <= rateLimitPerMinute
}

// pingLoop sends an application-level {"type":"ping"} every pingPeriod and
// closes the connection if no pong has been observed within
// heartbeatTimeout, per docs/websocket.md.
func (c *Client) pingLoop() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.close()
	}()

	for {
		select {
		case <-ticker.C:
			c.mu.Lock()
			sinceLastPong := time.Since(c.lastPong)
			c.mu.Unlock()
			if sinceLastPong > heartbeatTimeout {
				c.hub.metrics.heartbeatTimeouts.Inc()
				c.log.Info("driver heartbeat timed out", "driver_id", c.driverID)
				return
			}

			payload, err := json.Marshal(wsOutbound{Type: "ping", Timestamp: time.Now().UTC().Format(time.RFC3339Nano)})
			if err != nil {
				continue
			}
			select {
			case c.send <- payload:
			default:
				// Outbound buffer full; skip this tick rather than block.
			}
		case <-c.closed:
			return
		}
	}
}

// writePump drains the send channel to the WebSocket connection.
func (c *Client) writePump() {
	defer c.close()

	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-c.closed:
			return
		}
	}
}
