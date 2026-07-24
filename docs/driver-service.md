# Driver Service

> Driver registration, authentication, availability management, real-time location ingestion via WebSocket, and Redis GEO indexing.

---

## Responsibilities

1. Driver registration and JWT-based authentication
2. Availability toggle (`online` / `offline`)
3. Accept real-time GPS coordinates from drivers via WebSocket
4. Write driver location to Redis GEO index
5. Update driver metadata hash in Redis on every heartbeat
6. Publish `driver.location_updated` to Kafka (rate-limited)
7. Detect stale connections via server-side ping/pong
8. Expose `GetDriverStatus` gRPC endpoint for Matching Service

---

## REST Endpoints

| Method | Path | Auth | Description |
|---|---|---|---|
| POST | `/drivers/register` | None | Create new driver account |
| POST | `/drivers/login` | None | Authenticate and return JWT |
| PATCH | `/drivers/availability` | JWT | Toggle online/offline status |
| GET | `/drivers/me` | JWT | Get own profile |

### POST `/drivers/register`

**Request:**
```json
{
  "name": "John Driver",
  "email": "john@example.com",
  "password": "securepass123",
  "phone": "+14155550100",
  "vehicle_type": "standard"
}
```

**Response `201`:**
```json
{
  "id": "uuid",
  "name": "John Driver",
  "email": "john@example.com"
}
```

### POST `/drivers/login`

**Request:**
```json
{
  "email": "john@example.com",
  "password": "securepass123"
}
```

**Response `200`:**
```json
{
  "token": "eyJ...",
  "expires_at": "2026-07-25T10:00:00Z"
}
```

### PATCH `/drivers/availability`

**Request:**
```json
{
  "status": "online"
}
```

**Response `200`:**
```json
{
  "driver_id": "uuid",
  "status": "online"
}
```

---

## WebSocket Protocol

**Connection:** `ws://localhost:8080/ws/driver`  
**Headers:** `Authorization: Bearer <JWT>`

### Location Update (Driver → Server)

```json
{
  "type": "location",
  "lat": 37.7749,
  "lng": -122.4194,
  "heading": 270,
  "speed_kmh": 32.5,
  "timestamp": "2026-07-24T10:00:00.000Z"
}
```

**Processing pipeline:**
1. Parse and validate message (lat/lng bounds, required fields)
2. `GEOADD drivers:geo <lng> <lat> <driver_id>`
3. `HSET driver:<id> lat lng last_seen status`
4. Publish `driver.location_updated` to Kafka *(rate-limited: max 1 publish per 5s per driver)*

### Ping / Pong (Heartbeat)

Server sends every 15 seconds:
```json
{ "type": "ping" }
```

Client must respond within 10 seconds:
```json
{ "type": "pong" }
```

Failure to pong → server closes connection. Redis TTL (60s) expires driver hash → driver removed from matching pool.

### Trip Assignment Notification (Server → Driver)

When a trip is assigned, Notification Service pushes:
```json
{
  "type": "trip_assigned",
  "trip_id": "uuid",
  "pickup": { "lat": 37.77, "lng": -122.43 },
  "dropoff": { "lat": 37.79, "lng": -122.41 },
  "rider_name": "Alice",
  "fare_estimate": 12.50,
  "eta_seconds": 240
}
```

---

## Internal gRPC API

```protobuf
service DriverService {
  rpc GetDriverStatus(GetDriverStatusRequest) returns (DriverStatusResponse);
}

message GetDriverStatusRequest {
  string driver_id = 1;
}

message DriverStatusResponse {
  string driver_id = 1;
  string status    = 2;  // online | offline | reserved | in_trip
  double lat       = 3;
  double lng       = 4;
  int64  last_seen = 5;  // Unix timestamp
}
```

---

## Data Model

### PostgreSQL

```sql
CREATE TABLE drivers (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name          TEXT NOT NULL,
    email         TEXT UNIQUE NOT NULL,
    password_hash TEXT NOT NULL,
    phone         TEXT,
    vehicle_type  TEXT NOT NULL DEFAULT 'standard',
    status        TEXT NOT NULL DEFAULT 'offline',
    created_at    TIMESTAMPTZ DEFAULT NOW(),
    updated_at    TIMESTAMPTZ DEFAULT NOW()
);
```

### Redis

```
GEOADD  drivers:geo  <lng>  <lat>  <driver_id>        // GEO index
HSET    driver:<id>
          status     "online"
          lat        "37.7749"
          lng        "-122.4194"
          last_seen  "1721820000"
          trip_id    ""
          vehicle    "standard"
```

Redis hash TTL: **60 seconds**, refreshed on every heartbeat. If no heartbeat within 60s, hash expires and driver is considered offline.

---

## Kafka Events Published

| Topic | Trigger | Key |
|---|---|---|
| `driver.location_updated` | Location message received (rate-limited) | `driver_id` |
| `driver.status_changed` | Availability toggled or WebSocket disconnected | `driver_id` |

**`driver.location_updated` payload:**
```json
{
  "driver_id": "uuid",
  "lat": 37.7749,
  "lng": -122.4194,
  "heading": 270,
  "speed_kmh": 32.5,
  "timestamp": "2026-07-24T10:00:00Z"
}
```

---

## Prometheus Metrics

```
geodispatch_driver_active_connections        Gauge
geodispatch_driver_location_updates_total    Counter
geodispatch_driver_ws_messages_received_total Counter
geodispatch_driver_heartbeat_timeout_total   Counter
geodispatch_driver_registration_total        Counter
geodispatch_driver_login_total{result}       Counter
geodispatch_driver_redis_geoadd_duration_seconds Histogram
```

---

## Scaling Considerations

- Driver Service instances are stateless — WebSocket connection state is not shared.
- Use a **consistent-hash load balancer** keyed on `driver_id` to route reconnections to the same pod. This improves Redis write locality.
- At >1,000 concurrent WebSocket connections per pod: monitor goroutine count (`go_goroutines`). Each WebSocket runs two goroutines (reader + writer loop).
- Kafka publish rate-limiting (1 event per 5s per driver) prevents broker overload at large scale: at 10,000 drivers, max Kafka throughput = 2,000 msgs/sec (manageable).

---

## Failure Scenarios

| Scenario | Behavior |
|---|---|
| Pod crash | Connected drivers drop; reconnect via exp. backoff; Redis TTL expires stale entries |
| Redis unavailable | Location updates fail; service logs error; driver shown as offline in matching pool |
| Kafka unavailable | Location events not published; core WebSocket + Redis path unaffected |
| Client sends invalid coordinates | Message rejected with WebSocket error frame; connection remains open |
