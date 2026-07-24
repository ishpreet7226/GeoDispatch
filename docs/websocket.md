# WebSocket

> WebSocket lifecycle, driver location protocol, heartbeat management, and reconnection.

---

## Overview

GeoDispatch uses WebSockets for two distinct real-time channels:

| Channel | Direction | Purpose |
|---|---|---|
| `/ws/driver` | Bidirectional | Driver sends location updates; server sends trip assignments |
| `/ws/rider` | Server → Client | Server pushes trip lifecycle events to rider |

Both channels require JWT authentication on the HTTP Upgrade request.

---

## Connection Lifecycle

```
Client                                    Server
  │                                          │
  │──── GET /ws/driver HTTP/1.1 ────────────►│
  │     Upgrade: websocket                   │
  │     Authorization: Bearer <JWT>          │── Validate JWT
  │                                          │── Register connection in Hub
  │                                          │── Start reader goroutine
  │◄─── 101 Switching Protocols ─────────────│── Start writer goroutine
  │                                          │── Start ping goroutine (15s interval)
  │                                          │
  │──── {type:"location", ...} ─────────────►│── GEOADD + HSET in Redis
  │──── {type:"location", ...} ─────────────►│── GEOADD + HSET in Redis
  │                                          │
  │◄─── {type:"ping"} ───────────────────────│  (server → client, every 15s)
  │──── {type:"pong"} ──────────────────────►│  (client → server, within 10s)
  │                                          │
  │         (trip assigned)                  │
  │◄─── {type:"trip_assigned", ...} ─────────│
  │                                          │
  │  (clean disconnect)                      │
  │──── WS Close Frame ─────────────────────►│── Unregister from Hub
  │                                          │── HSET driver status offline
  │                                          │── Publish driver.status_changed
```

---

## Driver Location Update Messages

### Client → Server (Location Heartbeat)

Sent every **2 seconds** by the driver client.

```json
{
  "type":      "location",
  "lat":       37.7749,
  "lng":       -122.4194,
  "heading":   270,
  "speed_kmh": 32.5,
  "timestamp": "2026-07-24T10:00:00.000Z"
}
```

**Server processing:**
1. Validate message type and fields (lat: -90..90, lng: -180..180)
2. `GEOADD drivers:geo <lng> <lat> <driver_id>` → update GEO index
3. `HSET driver:<id> lat <lat> lng <lng> last_seen <now>` → update metadata
4. `EXPIRE driver:<id> 60` → reset TTL
5. Kafka publish (rate-limited: max 1 event per 5 seconds per driver)
6. Update in-memory `last_seen` map for heartbeat detection

### Client → Server (Availability)

```json
{
  "type":   "availability",
  "status": "offline"
}
```

Server processes this the same as a REST PATCH to `/drivers/availability`.

---

## Server → Client Messages

### Ping (Heartbeat Check)

```json
{ "type": "ping", "timestamp": "2026-07-24T10:00:00.000Z" }
```

Sent every **15 seconds** by the server. Client must respond with `pong` within 10 seconds.

If no `pong` received within 10 seconds:
1. Server closes WebSocket connection
2. Driver entry in Redis expires within 60 seconds (TTL)
3. Driver removed from matching pool

### Pong (Client → Server)

```json
{ "type": "pong" }
```

### Trip Assigned (Server → Driver)

```json
{
  "type":    "trip_assigned",
  "trip_id": "uuid",
  "payload": {
    "rider_name":    "Alice",
    "pickup":        { "lat": 37.77, "lng": -122.43, "address": "123 Main St" },
    "dropoff":       { "lat": 37.79, "lng": -122.41, "address": "456 Oak Ave" },
    "eta_seconds":   240,
    "fare_estimate": 17.50,
    "surge":         1.4
  }
}
```

---

## Rider WebSocket Messages

### Server → Rider (Trip Events)

```json
{
  "event":     "trip.created",
  "trip_id":   "uuid",
  "timestamp": "2026-07-24T10:00:00Z",
  "payload":   { ... }
}
```

See [notification-service.md](notification-service.md) for full payload schemas per event type.

---

## Goroutine Model Per Connection

Each WebSocket connection runs three goroutines:

```
Connection accepted
        │
        ├─► readPump()    Reads incoming messages from WebSocket
        │                 Passes to processing channel
        │                 Detects close / error → triggers cleanup
        │
        ├─► writePump()   Drains send channel → writes to WebSocket
        │                 Handles ping/pong at application level
        │                 Respects write deadlines
        │
        └─► pingLoop()    Sends {type:"ping"} every 15s
                          Cancels context if pong not received in 10s
```

This model ensures that:
- A slow client write never blocks the message reader
- A disconnected client is detected reliably via ping timeout
- goroutine leaks are prevented by always running cleanup on context cancellation

---

## Backpressure

```go
type Client struct {
    send chan []byte  // buffered, capacity=100
}
```

The `writePump` goroutine drains the `send` channel. If the channel is full (client too slow):
1. `send <- msg` is non-blocking — if full, message is **dropped**
2. `geodispatch_notification_messages_dropped_total` counter is incremented
3. Client reconnects and calls `GET /trips/:id` to resync state

This prevents slow clients from blocking Kafka consumer processing.

---

## Reconnection Protocol

**Client-side exponential backoff:**

```
attempt 1: wait 1s
attempt 2: wait 2s
attempt 3: wait 4s
attempt 4: wait 8s
...
max wait:  30s
```

On successful reconnect:
1. Re-authenticate with fresh JWT
2. Send location update immediately to restore Redis GEO entry
3. Call `GET /rides/:id` or `GET /trips/:id` to sync current state

---

## Multi-Instance WebSocket Routing

When the system runs multiple API Gateway or Notification Service instances:

```
Rider X is connected to Pod A
Kafka event for Rider X arrives at Pod B

Pod B:
  1. Check local Hub — rider X not found
  2. PUBLISH to Redis channel: notify:<rider_X_id>
  3. (Done)

Pod A:
  1. SUBSCRIBED to notify:<rider_X_id> channel
  2. Receives message from Redis
  3. Writes to Rider X's WebSocket
```

This eliminates the need for a centralized connection registry while supporting horizontal scaling.

---

## Security

- JWT validated on WebSocket upgrade (HTTP level, before connection established)
- Expired JWTs cause upgrade rejection (401)
- Message size limit: 64KB per message to prevent memory exhaustion
- Rate limiting: max 60 messages per minute per connection (prevents location spam flooding)
