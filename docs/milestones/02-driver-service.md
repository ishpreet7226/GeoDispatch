# Milestone 02 — Driver Service

> Driver registration, JWT authentication, availability management, WebSocket location ingestion, Redis writes, and Kafka publishing.

---

## Objective

Build the Driver Service — the highest-throughput service in the system. Drivers must be able to register, authenticate, toggle availability, and stream their GPS coordinates continuously via WebSocket. Every location update must land in Redis GEO within 100ms.

---

## Expected Outcome

- Driver can register, log in, and receive a JWT
- Driver connects via WebSocket and streams location updates
- Each location update writes to Redis GEO sorted set
- Each location update updates driver metadata hash in Redis
- Stale connections detected and cleaned up via ping/pong heartbeat
- `driver.location_updated` event published to Kafka (rate-limited to 1/5s per driver)
- Prometheus metrics exposed at `/metrics`
- 100 simulated drivers streaming at 1 update/sec — no goroutine leaks, no OOM

---

## Prerequisites

- Milestone 01 complete
- Docker Compose running (Redis, Kafka, PostgreSQL healthy)
- `pkg/auth`, `pkg/redis`, `pkg/kafka`, `pkg/logger`, `pkg/metrics`, `pkg/health` packages implemented

---

## Implementation Checklist

### Service Bootstrap (`cmd/driver-service/main.go`)

- [ ] Read config from environment variables
- [ ] Initialize logger, tracer, Prometheus registry
- [ ] Connect to PostgreSQL (`pgxpool`)
- [ ] Connect to Redis
- [ ] Connect to Kafka producer
- [ ] Register health checks (Redis ping, PostgreSQL `SELECT 1`)
- [ ] Start HTTP server on `DRIVER_SERVICE_PORT` (default `:8081`)
- [ ] Register routes (REST + WebSocket)
- [ ] Expose `/metrics`, `/healthz`, `/readyz`
- [ ] Graceful shutdown on `SIGINT` / `SIGTERM` (drain WebSocket connections, close DB pool)

### Repository Layer (`internal/driver/repository.go`)

- [ ] `CreateDriver(ctx, driver) (Driver, error)` — INSERT into `drivers` table
- [ ] `GetDriverByEmail(ctx, email) (Driver, error)` — SELECT by email
- [ ] `GetDriverByID(ctx, id) (Driver, error)` — SELECT by ID
- [ ] `UpdateDriverStatus(ctx, id, status) error` — UPDATE status field

### Service Layer (`internal/driver/service.go`)

- [ ] `Register(ctx, req) (Driver, error)` — hash password with bcrypt, call repository
- [ ] `Login(ctx, email, password) (string, error)` — verify password, generate JWT
- [ ] `ToggleAvailability(ctx, driverID, status) error` — validate status value, update DB + Redis
- [ ] `ProcessLocationUpdate(ctx, driverID, lat, lng, heading, speed) error` — write Redis GEO + Hash, publish Kafka (rate-limited)

### HTTP Handler (`internal/driver/handler.go`)

- [ ] `POST /drivers/register` → validate request → call `service.Register`
- [ ] `POST /drivers/login` → validate request → call `service.Login` → return JWT
- [ ] `PATCH /drivers/availability` → extract JWT → validate → call `service.ToggleAvailability`
- [ ] `GET /drivers/me` → extract JWT → return driver profile from DB

### WebSocket Handler (`internal/driver/websocket.go`)

- [ ] Upgrade HTTP connection to WebSocket (validate JWT before upgrade)
- [ ] Register connection in in-memory Hub (`sync.Map` or `sync.RWMutex`-protected map)
- [ ] Start `readPump` goroutine — reads incoming messages, routes by `type`
- [ ] Start `writePump` goroutine — drains `send` channel, writes to WebSocket
- [ ] Start `pingLoop` goroutine — sends `{type:"ping"}` every 15s, closes on timeout
- [ ] Handle `{type:"location"}` message — call `service.ProcessLocationUpdate`
- [ ] Handle `{type:"pong"}` message — reset heartbeat timer
- [ ] Handle `{type:"availability"}` message — call `service.ToggleAvailability`
- [ ] On disconnect: unregister from Hub, publish `driver.status_changed` to Kafka

### gRPC Server (`internal/driver/grpc.go`)

- [ ] Implement `DriverService` gRPC server (from `proto/driver/driver.proto`)
- [ ] `GetDriverStatus` — read from Redis HGETALL, return struct
- [ ] Register gRPC server on a separate port (`:8091`)

### Redis Operations

- [ ] `GEOADD drivers:geo <lng> <lat> <driver_id>` on every location message
- [ ] `HSET driver:<id> status lat lng last_seen trip_id vehicle` on every location message
- [ ] `EXPIRE driver:<id> 60` on every location message
- [ ] `ZADD region:drivers:<region_id> <score> <driver_id>` when driver goes online
- [ ] `SREM region:drivers:<region_id> <driver_id>` when driver goes offline
- [ ] `ZREM drivers:geo <driver_id>` when driver goes offline

### Kafka Publishing

- [ ] `driver.location_updated` — publish max once per 5 seconds per driver (use `sync.Map` tracking `lastPublished` timestamp)
- [ ] `driver.status_changed` — publish on availability toggle and on WebSocket disconnect

### Prometheus Metrics

- [ ] `geodispatch_driver_active_connections` Gauge
- [ ] `geodispatch_driver_location_updates_total` Counter
- [ ] `geodispatch_driver_registration_total` Counter
- [ ] `geodispatch_driver_login_total{result="success|failure"}` Counter
- [ ] `geodispatch_driver_redis_geoadd_duration_seconds` Histogram
- [ ] `geodispatch_driver_heartbeat_timeout_total` Counter

---

## Project Structure After Completion

```
backend/
  cmd/
    driver-service/
      main.go
  internal/
    driver/
      handler.go
      service.go
      repository.go
      websocket.go
      hub.go
      grpc.go
  proto/
    driver/
      driver.proto
      driver.pb.go       (generated)
      driver_grpc.pb.go  (generated)
deployments/
  docker/
    Dockerfile.driver-service
```

---

## APIs to Build

### REST

| Method | Path | Auth | Body |
|---|---|---|---|
| POST | `/drivers/register` | None | `{name, email, password, phone, vehicle_type}` |
| POST | `/drivers/login` | None | `{email, password}` |
| PATCH | `/drivers/availability` | JWT | `{status: "online"\|"offline"}` |
| GET | `/drivers/me` | JWT | — |
| GET | `/healthz` | None | — |
| GET | `/readyz` | None | — |
| GET | `/metrics` | None | — |

### WebSocket

- `WS /ws/driver` — JWT required in Authorization header

### gRPC

- `GetDriverStatus(driver_id)` on port `:8091`

---

## Protobuf

```protobuf
syntax = "proto3";
package driver.v1;
option go_package = "github.com/yourorg/geodispatch/proto/driver";

service DriverService {
  rpc GetDriverStatus (GetDriverStatusRequest) returns (DriverStatusResponse);
}

message GetDriverStatusRequest {
  string driver_id = 1;
}

message DriverStatusResponse {
  string driver_id = 1;
  string status    = 2;
  double lat       = 3;
  double lng       = 4;
  int64  last_seen = 5;
  string trip_id   = 6;
}
```

---

## SQL Migrations

No new migrations — schema created in Milestone 01. Migrations `000001_create_drivers` already covers this service.

---

## Docker Updates

Add to `docker-compose.yml`:

```yaml
driver-service:
  build:
    context: ./backend
    dockerfile: ../deployments/docker/Dockerfile.driver-service
  depends_on:
    postgres:  { condition: service_healthy }
    redis:     { condition: service_healthy }
    kafka:     { condition: service_healthy }
  env_file: .env
  environment:
    - SERVICE_NAME=driver-service
    - DRIVER_SERVICE_PORT=8081
  ports:
    - "8081:8081"
    - "8091:8091"   # gRPC
  healthcheck:
    test: ["CMD", "curl", "-f", "http://localhost:8081/healthz"]
    interval: 10s
    retries: 5
```

Create `deployments/docker/Dockerfile.driver-service` (multi-stage Go build, distroless runtime).

---

## Testing Checklist

- [ ] `POST /drivers/register` → `201` with driver data
- [ ] `POST /drivers/register` with existing email → `409 Conflict`
- [ ] `POST /drivers/login` with correct credentials → `200` with JWT
- [ ] `POST /drivers/login` with wrong password → `401`
- [ ] `PATCH /drivers/availability` with valid JWT → `200`
- [ ] `PATCH /drivers/availability` without JWT → `401`
- [ ] WebSocket connects with valid JWT → connection accepted
- [ ] WebSocket connects without JWT → `401` before upgrade
- [ ] Location message received → `GEORADIUS` returns driver within 100m
- [ ] Location message received → `HGETALL driver:<id>` shows updated lat/lng
- [ ] No location update for 65 seconds → driver hash expires in Redis
- [ ] Ping sent every 15s → observed in WebSocket frames
- [ ] No pong response → connection closed after 10s → confirmed by log
- [ ] `driver.location_updated` appears in Kafka topic after update
- [ ] Rate limit: 100 location messages in 5s → exactly 1 Kafka event published
- [ ] `/metrics` returns Prometheus text format
- [ ] `/healthz` → 200
- [ ] `/readyz` → 200 when Redis and PostgreSQL healthy
- [ ] `/readyz` → 503 when Redis is stopped

---

## Completion Criteria

✅ Driver registration, login, and availability toggle work end-to-end.  
✅ WebSocket accepts location updates and writes to Redis GEO correctly.  
✅ 100 simulated drivers streaming at 1 update/sec for 5 minutes: no OOM, goroutine count stable.  
✅ All listed Prometheus metrics visible at `/metrics`.  
✅ Unit tests for service layer and handler logic pass with ≥ 80% coverage.

---

## Suggested Git Commit Message

```
feat(driver-service): registration, auth, WebSocket location ingestion, Redis GEO writes

- REST: register, login, availability toggle, profile
- WebSocket: location updates, ping/pong heartbeat, clean disconnect
- Redis: GEOADD, HSET driver hash, EXPIRE 60s, GEO cleanup on offline
- Kafka: driver.location_updated (rate-limited 1/5s), driver.status_changed
- gRPC: GetDriverStatus server on :8091
- Prometheus: active_connections, location_updates, heartbeat_timeout gauges/counters
- Docker: Dockerfile.driver-service, docker-compose.yml service block

Closes #2
```

---

## Prompt for Claude Code

> **Use this prompt to implement Milestone 02 in full.**

---

You are implementing Milestone 02 (Driver Service) of GeoDispatch — a production-inspired distributed systems backend in Go.

**Prerequisite context:** Milestone 01 is complete. The following shared packages exist in `backend/pkg/`:
- `pkg/auth` — `GenerateToken`, `ValidateToken`
- `pkg/redis` — `NewClient` returning `*redis.Client`
- `pkg/kafka` — `Producer` and `Consumer` wrappers
- `pkg/logger` — `NewLogger` returning `*zap.Logger`
- `pkg/metrics` — Prometheus helpers
- `pkg/health` — `NewChecker` with `AddCheck`, `LivenessHandler`, `ReadinessHandler`
- `pkg/geo` — `Haversine`, `GeohashRegion`, `EstimateETA`
- `pkg/postgres` — `NewPool` returning `*pgxpool.Pool`
- `pkg/tracing` — `InitTracer`

**Full service specification is in:**
- `/Users/ishpreetsingh/Desktop/Projects/GeoDispatch/docs/driver-service.md`
- `/Users/ishpreetsingh/Desktop/Projects/GeoDispatch/docs/redis.md`
- `/Users/ishpreetsingh/Desktop/Projects/GeoDispatch/docs/websocket.md`

**Your task:** Implement the Driver Service from scratch. No business logic exists yet.

---

### What to implement:

**1. Protobuf** (`backend/proto/driver/driver.proto`)

```protobuf
syntax = "proto3";
package driver.v1;
option go_package = "github.com/yourorg/geodispatch/proto/driver";

service DriverService {
  rpc GetDriverStatus (GetDriverStatusRequest) returns (DriverStatusResponse);
}

message GetDriverStatusRequest { string driver_id = 1; }
message DriverStatusResponse {
  string driver_id = 1;
  string status    = 2;
  double lat       = 3;
  double lng       = 4;
  int64  last_seen = 5;
  string trip_id   = 6;
}
```

Run `./scripts/generate-proto.sh` to generate `.pb.go` files.

**2. Data Types** (`internal/driver/model.go`)

```go
type Driver struct {
    ID           string
    Name         string
    Email        string
    PasswordHash string
    Phone        string
    VehicleType  string
    Status       string  // offline | online | reserved | in_trip
    CreatedAt    time.Time
    UpdatedAt    time.Time
}

type RegisterRequest struct {
    Name        string `json:"name" validate:"required"`
    Email       string `json:"email" validate:"required,email"`
    Password    string `json:"password" validate:"required,min=8"`
    Phone       string `json:"phone"`
    VehicleType string `json:"vehicle_type"`
}

type LoginRequest struct {
    Email    string `json:"email"`
    Password string `json:"password"`
}

type LocationMessage struct {
    Type      string  `json:"type"`
    Lat       float64 `json:"lat"`
    Lng       float64 `json:"lng"`
    Heading   float64 `json:"heading"`
    SpeedKmh  float64 `json:"speed_kmh"`
    Timestamp string  `json:"timestamp"`
}
```

**3. Repository** (`internal/driver/repository.go`)

Interface:
```go
type Repository interface {
    Create(ctx context.Context, d Driver) (Driver, error)
    GetByEmail(ctx context.Context, email string) (Driver, error)
    GetByID(ctx context.Context, id string) (Driver, error)
    UpdateStatus(ctx context.Context, id, status string) error
}
```

Implement with `pgxpool`. Use parameterized queries. Return `ErrNotFound` sentinel for missing rows.

**4. Service** (`internal/driver/service.go`)

```go
type Service struct {
    repo      Repository
    redis     *redis.Client
    producer  *kafka.Producer
    auth      *auth.Manager  // wraps GenerateToken/ValidateToken
    logger    *zap.Logger
    metrics   *DriverMetrics
    rateLimit sync.Map       // driver_id -> last_published time.Time
}
```

Methods:
- `Register(ctx, req RegisterRequest) (Driver, error)` — bcrypt hash password, repo.Create
- `Login(ctx, email, password string) (string, error)` — verify bcrypt, generate JWT
- `ToggleAvailability(ctx, driverID, status string) error` — update DB + Redis HSET + publish driver.status_changed
- `ProcessLocationUpdate(ctx, driverID string, msg LocationMessage) error`:
  1. `GEOADD drivers:geo <lng> <lat> <driverID>`
  2. `HSET driver:<driverID> status lat lng last_seen trip_id vehicle`
  3. `EXPIRE driver:<driverID> 60`
  4. `ZADD region:drivers:<geohash5> <score=1> <driverID>` (for pricing region tracking)
  5. Kafka publish (rate-limited: if `time.Since(lastPublished) < 5s`, skip)
  6. Update `rateLimit` map

**5. WebSocket Hub** (`internal/driver/hub.go`)

```go
type Hub struct {
    clients map[string]*Client  // driver_id -> Client
    mu      sync.RWMutex
}

type Client struct {
    driverID string
    conn     *websocket.Conn
    send     chan []byte   // buffered, capacity=100
    hub      *Hub
}
```

Hub methods: `Register(c *Client)`, `Unregister(c *Client)`, `Send(driverID string, msg []byte) bool`

Each client runs 3 goroutines: `readPump`, `writePump`, `pingLoop`.

`readPump`: read message → unmarshal type field → route to `location`, `pong`, `availability` handlers.
`writePump`: drain `send` channel → write to WebSocket (with write deadline).
`pingLoop`: ticker every 15s → write `{type:"ping"}` to send channel → if no pong received within 10s → close connection.

**6. HTTP Handler** (`internal/driver/handler.go`)

Use `net/http` standard library. No framework. Register routes on a `*http.ServeMux`.

Middleware: JWT extraction from `Authorization: Bearer <token>` header. Set driver ID in `context.Context`.

Endpoints: `POST /drivers/register`, `POST /drivers/login`, `PATCH /drivers/availability`, `GET /drivers/me`, `GET /ws/driver` (WebSocket upgrade).

**7. gRPC Server** (`internal/driver/grpc.go`)

Implement the generated `DriverServiceServer` interface. `GetDriverStatus` reads from Redis `HGETALL driver:<id>`.

**8. Entry Point** (`cmd/driver-service/main.go`)

Wire everything together:
1. Load env vars (use `os.Getenv` with defaults)
2. Init logger, tracer
3. Connect to PostgreSQL, Redis, Kafka producer
4. Create repo, service, hub, gRPC server
5. Create health checker — add Redis and PostgreSQL checks
6. Create HTTP mux — register all routes + /metrics + /healthz + /readyz
7. Start gRPC server on :8091 in goroutine
8. Start HTTP server on :8081
9. Listen for SIGINT/SIGTERM — graceful shutdown

**9. Dockerfile** (`deployments/docker/Dockerfile.driver-service`)

Multi-stage: builder (golang:1.23-alpine), runtime (distroless/static:nonroot). Build target: `./cmd/driver-service`. Port EXPOSE 8081.

**10. Docker Compose**

Add `driver-service` service to `docker-compose.yml` (see milestone spec above).

**11. Unit Tests**

Write tests for `service.go`:
- `TestRegister_Success`
- `TestRegister_DuplicateEmail`
- `TestLogin_Success`
- `TestLogin_WrongPassword`
- `TestProcessLocationUpdate_RateLimit` (verify Kafka publish called max 1/5s)

Use `testify/mock` for Repository and Kafka Producer mocks.

---

### Constraints:
- Use only `net/http` for HTTP (no Gin, Echo, or Chi)
- Use `nhooyr.io/websocket` or `gorilla/websocket` for WebSocket
- Use `golang.org/x/crypto/bcrypt` for password hashing
- Follow the exactly the message formats in `docs/websocket.md`
- Redis key patterns must exactly match `docs/redis.md`
- Kafka topic must be `driver.location_updated` with key = `driver_id`
- Do NOT implement Matching, Trip, Pricing, or Notification logic
