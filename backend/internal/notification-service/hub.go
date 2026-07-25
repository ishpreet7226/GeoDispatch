package notification

import (
	"context"
	"log/slog"
	"sync"

	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
)

const redisChannelPrefix = "notify:"

// Hub tracks connected WebSocket clients (riders and drivers share one
// registry, keyed by user_id) and fans out pushes across pods via Redis
// Pub/Sub, per docs/notification-service.md's "Multi-Instance Routing"
// section.
type Hub struct {
	mu      sync.RWMutex
	clients map[string]*Client
	subs    map[string]*redis.PubSub

	redis   *redis.Client
	metrics *WSMetrics
	log     *slog.Logger
}

// NewHub returns an empty Hub. redisClient may be nil, in which case
// cross-pod routing is disabled and only locally-connected clients receive
// pushes.
func NewHub(redisClient *redis.Client, m *WSMetrics, log *slog.Logger) *Hub {
	return &Hub{
		clients: make(map[string]*Client),
		subs:    make(map[string]*redis.PubSub),
		redis:   redisClient,
		metrics: m,
		log:     log,
	}
}

func (h *Hub) register(c *Client) {
	h.mu.Lock()
	h.clients[c.userID] = c
	h.mu.Unlock()
	h.metrics.activeConnections.Set(float64(h.Count()))

	if h.redis == nil {
		return
	}
	// Subscribe to this user's Redis channel so pushes published by other
	// pods (because a Kafka event was consumed there) reach this
	// connection.
	sub := h.redis.Subscribe(context.Background(), redisChannelPrefix+c.userID)
	h.mu.Lock()
	h.subs[c.userID] = sub
	h.mu.Unlock()

	go func() {
		for msg := range sub.Channel() {
			h.mu.RLock()
			cur, ok := h.clients[c.userID]
			h.mu.RUnlock()
			if !ok || cur != c {
				return
			}
			select {
			case cur.send <- []byte(msg.Payload):
				h.metrics.redisPubsubMessages.Inc()
			default:
				h.metrics.messagesDropped.Inc()
			}
		}
	}()
}

func (h *Hub) unregister(c *Client) {
	h.mu.Lock()
	if existing, ok := h.clients[c.userID]; ok && existing == c {
		delete(h.clients, c.userID)
	}
	sub, hasSub := h.subs[c.userID]
	if hasSub {
		delete(h.subs, c.userID)
	}
	h.mu.Unlock()

	if hasSub {
		_ = sub.Close()
	}
	h.metrics.activeConnections.Set(float64(h.Count()))
}

// Count returns the number of currently connected clients on this pod.
func (h *Hub) Count() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

// Push delivers message to user_id: directly if connected to this pod, or
// via Redis Publish so another pod holding the connection can deliver it,
// per docs/notification-service.md. Delivery is fire-and-forget: if the
// user isn't connected anywhere, the message is dropped.
func (h *Hub) Push(ctx context.Context, userID string, message []byte) {
	h.mu.RLock()
	c, ok := h.clients[userID]
	h.mu.RUnlock()

	if ok {
		select {
		case c.send <- message:
		default:
			h.metrics.messagesDropped.Inc()
			h.log.Warn("dropping message: send buffer full", "user_id", userID)
		}
		return
	}

	if h.redis == nil {
		return
	}
	if err := h.redis.Publish(ctx, redisChannelPrefix+userID, message).Err(); err != nil {
		h.log.Warn("redis publish failed", "user_id", userID, "error", err)
	}
}

// RegisterTestClient registers a connection-less client under userID and
// returns its send channel, for tests that only need to observe messages
// pushed by the Kafka consumer pipeline without a real WebSocket.
func (h *Hub) RegisterTestClient(userID string) <-chan []byte {
	c := &Client{send: make(chan []byte, sendBufferSize), userID: userID, closed: make(chan struct{})}
	h.register(c)
	return c.send
}

// Client represents a single authenticated rider or driver WebSocket
// connection.
type Client struct {
	hub    *Hub
	conn   *websocket.Conn
	log    *slog.Logger
	send   chan []byte
	userID string

	closeOnce sync.Once
	closed    chan struct{}
}

func newClient(hub *Hub, conn *websocket.Conn, log *slog.Logger, userID string) *Client {
	return &Client{
		hub:    hub,
		conn:   conn,
		log:    log,
		send:   make(chan []byte, sendBufferSize),
		userID: userID,
		closed: make(chan struct{}),
	}
}

func (c *Client) run() {
	c.hub.register(c)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); c.writePump() }()
	go func() { defer wg.Done(); c.readPump() }()
	wg.Wait()

	c.hub.unregister(c)
}

func (c *Client) close() {
	c.closeOnce.Do(func() {
		close(c.closed)
		_ = c.conn.Close()
	})
}

// readPump discards inbound client messages (this is a push-only gateway
// per docs/notification-service.md) but must keep reading to detect
// disconnects and respond to control frames.
func (c *Client) readPump() {
	defer c.close()
	c.conn.SetReadLimit(maxMessageSize)
	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			return
		}
	}
}

func (c *Client) writePump() {
	defer c.close()
	for {
		select {
		case msg, ok := <-c.send:
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
			c.hub.metrics.messagesSent.Inc()
		case <-c.closed:
			return
		}
	}
}

const (
	maxMessageSize = 4096
	sendBufferSize = 100
)
