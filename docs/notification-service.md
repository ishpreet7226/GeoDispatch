# Notification Service

> Kafka-to-WebSocket event fan-out with multi-instance routing via Redis Pub/Sub.

---

## Responsibilities

1. Maintain a registry of active WebSocket connections (rider and driver)
2. Consume trip lifecycle events from Kafka
3. Route events to the correct connected client via WebSocket
4. Use Redis Pub/Sub for multi-instance fan-out
5. Handle disconnected clients gracefully (no crash, no blocking)

---

## WebSocket Connection Management

### Connection Registry (Per Instance)

```go
type Hub struct {
    connections map[string]*websocket.Conn  // user_id → conn
    mu          sync.RWMutex
}
```

- Each Notification Service pod holds a **subset** of active WebSocket connections.
- On connection: `hub.Register(user_id, conn)`
- On disconnect: `hub.Unregister(user_id)`

### Multi-Instance Routing (Redis Pub/Sub)

When a Kafka event arrives for `user_id`:
1. Check if `user_id` has a local connection → push directly
2. If not local → publish to Redis channel `notify:<user_id>`
3. Other pods subscribed to that channel receive and push

```
Notification Pod A (holds rider X's WS)     Notification Pod B
        │                                         │
        │ subscribed to: notify:<rider_X>         │
        │                                         │
        │  ←── Redis PUBLISH notify:<rider_X> ───  │
        │                  (from Kafka consumer    │
        │                   on Pod B)              │
        │                                         │
        ├── push to rider X WebSocket             │
```

---

## WebSocket Client Endpoints

| URL | User | Description |
|---|---|---|
| `ws://localhost:8080/ws/rider` | Rider | Receives trip lifecycle events |
| `ws://localhost:8080/ws/driver` | Driver | Receives trip assignment events (shared with Driver Service) |

**Connection auth:** `Authorization: Bearer <JWT>` header required on upgrade.

---

## Event Message Format

All messages pushed to clients follow this structure:

```json
{
  "event":     "trip.created",
  "trip_id":   "uuid",
  "timestamp": "2026-07-24T10:00:00Z",
  "payload":   { ... }
}
```

### trip.created → Driver

```json
{
  "event": "trip.created",
  "trip_id": "uuid",
  "timestamp": "2026-07-24T10:00:00Z",
  "payload": {
    "rider_name":    "Alice",
    "pickup":        { "lat": 37.77, "lng": -122.43 },
    "dropoff":       { "lat": 37.79, "lng": -122.41 },
    "eta_seconds":   240,
    "fare_estimate": 17.50,
    "surge":         1.4
  }
}
```

### trip.created → Rider

```json
{
  "event": "trip.created",
  "trip_id": "uuid",
  "timestamp": "2026-07-24T10:00:00Z",
  "payload": {
    "driver_name":   "John Driver",
    "vehicle_type":  "standard",
    "eta_seconds":   240,
    "fare_estimate": 17.50
  }
}
```

### trip.accepted → Rider

```json
{
  "event": "trip.accepted",
  "trip_id": "uuid",
  "timestamp": "2026-07-24T10:01:00Z",
  "payload": {
    "driver_name": "John Driver",
    "eta_seconds": 180
  }
}
```

### trip.completed → Rider

```json
{
  "event": "trip.completed",
  "trip_id": "uuid",
  "timestamp": "2026-07-24T10:30:00Z",
  "payload": {
    "final_fare": 18.25,
    "duration_min": 28
  }
}
```

### ride.unmatched → Rider

```json
{
  "event": "ride.unmatched",
  "ride_request_id": "uuid",
  "timestamp": "2026-07-24T10:01:30Z",
  "payload": {
    "message": "No drivers available nearby. Please try again."
  }
}
```

---

## Kafka Integration

**Consumed topics:**
- `trip.created`
- `trip.accepted`
- `trip.started`
- `trip.completed`
- `trip.cancelled`
- `ride.unmatched`
- `driver.reserved`

**Consumer group:** `notification-service-cg`

**Processing:** Fire-and-forget. If a client is offline, the event is dropped (not retried). Clients sync state via `GET /trips/:id` on reconnect.

---

## Backpressure and Slow Clients

Each WebSocket connection has a **per-connection send channel** (buffered, depth=100):

```go
type Client struct {
    userID  string
    conn    *websocket.Conn
    send    chan []byte  // buffered channel
}
```

- Messages are placed into `send` channel (non-blocking).
- If `send` is full: drop oldest message, log a warning, increment `geodispatch_notification_dropped_total`.
- A dedicated goroutine drains the channel and writes to the WebSocket.
- This prevents a slow client from blocking Kafka consumer processing.

---

## Reconnection Handling

On client reconnect, the client should:
1. Re-establish WebSocket connection
2. Call `GET /rides/:id` or `GET /trips/:id` to sync current state
3. Subscribe to further push events

The Notification Service does NOT buffer events for offline clients. Clients are responsible for state resync on reconnect.

---

## Prometheus Metrics

```
geodispatch_notification_connections_active              Gauge
geodispatch_notification_messages_sent_total{event}      Counter
geodispatch_notification_messages_dropped_total          Counter
geodispatch_notification_send_duration_seconds           Histogram
geodispatch_notification_kafka_events_processed_total    Counter
geodispatch_notification_redis_pubsub_messages_total     Counter
```

---

## Scaling Considerations

- Each pod holds a subset of WebSocket connections (~50k per pod with Go goroutines).
- At N pods, Redis Pub/Sub adds one extra hop for cross-pod routing (sub-1ms additional latency).
- For extreme scale (millions of connections): replace Redis Pub/Sub with a dedicated message broker (e.g., NATS JetStream) for inter-pod routing.
- Consistent-hash load balancing on `user_id` reduces cross-pod hops by routing the same user's reconnects to the same pod.

---

## Failure Scenarios

| Scenario | Behavior |
|---|---|
| Pod crash | Connected clients drop and reconnect; they sync state via REST |
| Redis Pub/Sub unavailable | Cross-pod routing fails; local connections still receive notifications |
| Kafka consumer lag | Notifications delayed by lag; Grafana alert fires if lag > 1000 |
| Client WebSocket slow (backpressure) | Messages dropped after buffer full; client syncs on reconnect |
