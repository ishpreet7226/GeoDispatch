# Milestone 03 — Rider Service

> Rider registration, authentication, ride request submission, surge pricing call, and Kafka publishing.

---

## Objective

Build the Rider Service. Riders must be able to register, authenticate, and submit ride requests. Each ride request must persist to PostgreSQL and publish to Kafka. The service must call the Pricing Service gRPC endpoint for the surge multiplier — with a fallback to 1.0x if Pricing is unavailable.

**Note:** The Pricing Service does not exist yet. In this milestone, the gRPC call will use a stub client that always returns 1.0x. The real client is wired in Milestone 09.

---

## Expected Outcome

- Rider can register and log in
- Rider submits `POST /rides` → ride request persisted in PostgreSQL
- `ride.requested` event published to Kafka with correct payload
- Surge multiplier returned to rider in 202 response (stub: 1.0x for now)
- Invalid coordinates rejected with `400 Bad Request`
- Rider with active pending request cannot submit another
- `/metrics`, `/healthz`, `/readyz` working

---

## Prerequisites

- Milestone 01 complete (shared packages)
- Milestone 02 complete (Driver Service running — not depended on, but CI must pass)
- Docker Compose running (PostgreSQL and Kafka healthy)

---

## Implementation Checklist

### Service Bootstrap (`cmd/rider-service/main.go`)

- [ ] Read config from env
- [ ] Initialize logger, tracer, Prometheus
- [ ] Connect to PostgreSQL, Kafka producer
- [ ] Create gRPC client for Pricing Service (stub returning 1.0x until M09)
- [ ] Register health checks
- [ ] Start HTTP server on `:8082`
- [ ] Expose `/metrics`, `/healthz`, `/readyz`
- [ ] Graceful shutdown

### Repository Layer (`internal/rider/repository.go`)

- [ ] `CreateRider(ctx, rider) (Rider, error)`
- [ ] `GetRiderByEmail(ctx, email) (Rider, error)`
- [ ] `GetRiderByID(ctx, id) (Rider, error)`
- [ ] `CreateRideRequest(ctx, req) (RideRequest, error)`
- [ ] `GetRideRequest(ctx, id) (RideRequest, error)`
- [ ] `GetActiveRideRequest(ctx, riderID) (RideRequest, error)` — pending or matched
- [ ] `UpdateRideRequestStatus(ctx, id, status) error`

### Service Layer (`internal/rider/service.go`)

- [ ] `Register(ctx, req) (Rider, error)` — bcrypt password, INSERT
- [ ] `Login(ctx, email, password) (string, error)` — verify, JWT
- [ ] `CreateRideRequest(ctx, riderID, req) (RideRequest, error)`:
  1. Validate coordinates
  2. Compute `region_id = geo.GeohashRegion(pickup_lat, pickup_lng)`
  3. Check for existing active request (reject with `ErrDuplicateRequest`)
  4. Call Pricing Service gRPC: `GetSurgeMultiplier(region_id)` with 500ms timeout — fallback to 1.0x
  5. INSERT ride_request with computed `expires_at = now + 5min`
  6. Publish `ride.requested` to Kafka
  7. Return ride request
- [ ] `CancelRideRequest(ctx, riderID, requestID) error` — validate ownership, update status to `cancelled`
- [ ] `GetRideStatus(ctx, riderID, requestID) (RideStatus, error)` — query ride_request + joined trip if exists

### HTTP Handler (`internal/rider/handler.go`)

- [ ] `POST /riders/register`
- [ ] `POST /riders/login`
- [ ] `POST /rides` — JWT auth, call `service.CreateRideRequest`
- [ ] `DELETE /rides/:id` — JWT auth, call `service.CancelRideRequest`
- [ ] `GET /rides/:id` — JWT auth, return ride/trip status

### Kafka Publishing

- [ ] Topic: `ride.requested`
- [ ] Key: `rider_id`
- [ ] Payload (see `docs/rider-service.md` for full schema)

### Prometheus Metrics

- [ ] `geodispatch_ride_requests_total{status}` Counter
- [ ] `geodispatch_ride_cancellations_total` Counter
- [ ] `geodispatch_rider_registration_total` Counter
- [ ] `geodispatch_rider_login_total{result}` Counter
- [ ] `geodispatch_pricing_rpc_duration_seconds` Histogram (stub returns immediately)
- [ ] `geodispatch_ride_request_duration_seconds` Histogram

---

## Project Structure After Completion

```
backend/
  cmd/
    rider-service/
      main.go
  internal/
    rider/
      handler.go
      service.go
      repository.go
      model.go
deployments/
  docker/
    Dockerfile.rider-service
```

---

## APIs to Build

| Method | Path | Auth | Description |
|---|---|---|---|
| POST | `/riders/register` | None | Create rider account |
| POST | `/riders/login` | None | Return JWT |
| POST | `/rides` | JWT | Submit ride request |
| DELETE | `/rides/:id` | JWT | Cancel pending ride |
| GET | `/rides/:id` | JWT | Poll ride/trip status |
| GET | `/riders/me` | JWT | Get own profile |
| GET | `/healthz` | None | Liveness |
| GET | `/readyz` | None | Readiness |
| GET | `/metrics` | None | Prometheus |

---

## SQL Migrations

No new migrations. Tables `riders` and `ride_requests` were created in Milestone 01.

---

## Docker Updates

```yaml
rider-service:
  build:
    context: ./backend
    dockerfile: ../deployments/docker/Dockerfile.rider-service
  depends_on:
    postgres: { condition: service_healthy }
    kafka:    { condition: service_healthy }
  env_file: .env
  environment:
    - SERVICE_NAME=rider-service
    - RIDER_SERVICE_PORT=8082
    - PRICING_SERVICE_ADDR=pricing-service:8094  # stub: not yet running
  ports:
    - "8082:8082"
  healthcheck:
    test: ["CMD", "curl", "-f", "http://localhost:8082/healthz"]
    interval: 10s
    retries: 5
```

---

## Testing Checklist

- [ ] `POST /riders/register` → 201
- [ ] `POST /riders/register` duplicate email → 409
- [ ] `POST /riders/login` correct credentials → 200 with JWT
- [ ] `POST /riders/login` wrong password → 401
- [ ] `POST /rides` with valid body → 202 with `ride_request_id`
- [ ] `POST /rides` with invalid lat (> 90) → 400
- [ ] `POST /rides` with active pending request → 422
- [ ] `POST /rides` → `ride_requests` row in PostgreSQL with status=`pending`
- [ ] `POST /rides` → `ride.requested` event in Kafka topic
- [ ] Kafka event contains correct `pickup_lat`, `pickup_lng`, `region_id`
- [ ] `DELETE /rides/:id` → status updated to `cancelled`
- [ ] `DELETE /rides/:id` for another rider's request → 403
- [ ] `GET /rides/:id` → returns current status
- [ ] Pricing Service unavailable → ride request still succeeds with `surge_multiplier=1.0`
- [ ] `/readyz` → 503 when PostgreSQL is stopped

---

## Completion Criteria

✅ Full rider auth and ride request flow works end-to-end.  
✅ Every successful `POST /rides` produces a `ride.requested` Kafka event.  
✅ Invalid inputs correctly rejected with appropriate HTTP status codes.  
✅ Pricing Service unavailability does not block ride request submission.

---

## Suggested Git Commit Message

```
feat(rider-service): registration, auth, ride request submission, Kafka publishing

- REST: register, login, POST/DELETE/GET rides, GET /me
- Kafka: ride.requested published on every valid ride request (key=rider_id)
- Pricing gRPC: stub client returning 1.0x (wired in M09)
- Validation: coordinate bounds, duplicate request check
- Fallback: pricing unavailable → surge=1.0x, request proceeds
- Prometheus metrics: ride_requests_total, login, pricing_rpc duration
- Docker: Dockerfile.rider-service, docker-compose.yml service block

Closes #3
```

---

## Prompt for Claude Code

> **Use this prompt to implement Milestone 03 in full.**

---

You are implementing Milestone 03 (Rider Service) of GeoDispatch — a distributed systems backend in Go.

**Context:** Milestones 01 and 02 are complete. Shared packages in `backend/pkg/` are available (auth, redis, kafka, logger, metrics, health, geo, postgres, tracing). The Driver Service is running.

**Full specification:** `/Users/ishpreetsingh/Desktop/Projects/GeoDispatch/docs/rider-service.md`

**Your task:** Implement the Rider Service. Do NOT implement matching or trip logic.

---

### What to implement:

**1. Data Models** (`internal/rider/model.go`)

```go
type Rider struct {
    ID           string
    Name         string
    Email        string
    PasswordHash string
    Phone        string
    CreatedAt    time.Time
}

type RideRequest struct {
    ID              string
    RiderID         string
    Status          string   // pending | matched | unmatched | cancelled
    PickupLat       float64
    PickupLng       float64
    DropoffLat      float64
    DropoffLng      float64
    VehicleType     string
    SurgeMultiplier float64
    RegionID        string
    RequestedAt     time.Time
    ExpiresAt       time.Time
}

type CreateRideRequest struct {
    PickupLat   float64 `json:"pickup_lat"`
    PickupLng   float64 `json:"pickup_lng"`
    DropoffLat  float64 `json:"dropoff_lat"`
    DropoffLng  float64 `json:"dropoff_lng"`
    VehicleType string  `json:"vehicle_type"`
}
```

**2. Repository** (`internal/rider/repository.go`)

All methods listed in the implementation checklist above. Use `pgxpool` with parameterized queries.

**3. Pricing Stub** (`internal/rider/pricing_client.go`)

```go
type PricingClient interface {
    GetSurgeMultiplier(ctx context.Context, regionID string) (float64, error)
}

// StubPricingClient always returns 1.0 (used until Milestone 09)
type StubPricingClient struct{}
func (s *StubPricingClient) GetSurgeMultiplier(ctx context.Context, regionID string) (float64, error) {
    return 1.0, nil
}
```

**4. Service** (`internal/rider/service.go`)

Implement all methods in the checklist. Key logic for `CreateRideRequest`:
- Validate: `lat` must be -90..90, `lng` must be -180..180. Return `ErrInvalidCoordinates` if not.
- Check active request: call `repo.GetActiveRideRequest`. If found and status is `pending` or `matched`, return `ErrDuplicateRequest`.
- Call pricing client with 500ms timeout via `context.WithTimeout`. On error, use `multiplier = 1.0`.
- INSERT ride_request with `expires_at = time.Now().Add(5 * time.Minute)`.
- Publish to Kafka topic `ride.requested` with key = `riderID`. Payload:
```json
{
  "ride_request_id": "uuid",
  "rider_id": "uuid",
  "pickup_lat": 37.77,
  "pickup_lng": -122.41,
  "dropoff_lat": 37.79,
  "dropoff_lng": -122.40,
  "vehicle_type": "standard",
  "surge_multiplier": 1.0,
  "region_id": "9q8yy",
  "requested_at": "...",
  "expires_at": "..."
}
```

**5. Handler** (`internal/rider/handler.go`)

Use `net/http`. No framework. Parse path parameters manually or use `http.ServeMux` pattern matching (Go 1.22+ supports `{id}` wildcards).

Return JSON for all responses. Set `Content-Type: application/json`. Use consistent error response format:
```json
{ "error": "error_code", "message": "human readable" }
```

**6. Entry Point** (`cmd/rider-service/main.go`)

Wire: logger → tracer → postgres pool → kafka producer → stub pricing client → repo → service → handler → health checker → HTTP server.

**7. Dockerfile** (`deployments/docker/Dockerfile.rider-service`)

Same pattern as driver-service Dockerfile. Build target: `./cmd/rider-service`. Port 8082.

**8. Unit Tests**

Test `service.go`:
- `TestCreateRideRequest_Success` — mock repo returns no active request, kafka publish called
- `TestCreateRideRequest_DuplicateRequest` — mock repo returns existing pending request → returns error
- `TestCreateRideRequest_InvalidCoordinates` — lat=200 → returns validation error
- `TestCreateRideRequest_PricingUnavailable` — pricing client returns error → surge=1.0, request still succeeds
- `TestCancelRideRequest_Success`
- `TestCancelRideRequest_WrongOwner` — rider ID mismatch → forbidden error

---

### Constraints:
- Use `net/http` only (no Gin/Echo/Chi)
- Use `golang.org/x/crypto/bcrypt` for password hashing
- Kafka message key must be `rider_id` (as bytes)
- Region ID must use `pkg/geo.GeohashRegion(pickup_lat, pickup_lng)` (first 5 chars)
- Do NOT call actual Pricing Service gRPC (use stub)
- Do NOT implement WebSocket in this service
