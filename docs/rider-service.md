# Rider Service

> Rider registration, authentication, and ride request submission.

---

## Responsibilities

1. Rider registration and JWT authentication
2. Accept ride requests (pickup coordinates, dropoff coordinates, vehicle preference)
3. Call Pricing Service (gRPC) to get the current surge multiplier
4. Persist ride request to PostgreSQL
5. Publish `ride.requested` to Kafka to trigger async matching
6. Handle rider-initiated ride cancellations
7. Provide ride request status for polling

---

## REST Endpoints

| Method | Path | Auth | Description |
|---|---|---|---|
| POST | `/riders/register` | None | Create rider account |
| POST | `/riders/login` | None | Authenticate and return JWT |
| POST | `/rides` | JWT | Submit ride request |
| DELETE | `/rides/:id` | JWT | Cancel a pending ride |
| GET | `/rides/:id` | JWT | Poll ride/trip status |
| GET | `/riders/me` | JWT | Get own profile |

### POST `/riders/register`

**Request:**
```json
{
  "name": "Alice Rider",
  "email": "alice@example.com",
  "password": "securepass123",
  "phone": "+14155550101"
}
```

**Response `201`:**
```json
{
  "id": "uuid",
  "name": "Alice Rider",
  "email": "alice@example.com"
}
```

### POST `/riders/login`

**Request:**
```json
{
  "email": "alice@example.com",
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

### POST `/rides`

**Request:**
```json
{
  "pickup_lat": 37.7749,
  "pickup_lng": -122.4194,
  "dropoff_lat": 37.7899,
  "dropoff_lng": -122.4094,
  "vehicle_type": "standard"
}
```

**Processing flow:**
1. Validate coordinates (lat: -90..90, lng: -180..180)
2. Compute `region_id = geohash(pickup_lat, pickup_lng)[:5]`
3. gRPC call → Pricing Service: `GetSurgeMultiplier(region_id)` → `{multiplier, base_fare}`
4. INSERT into `ride_requests`
5. Publish `ride.requested` to Kafka
6. Return `202 Accepted`

**Response `202`:**
```json
{
  "ride_request_id": "uuid",
  "status": "pending",
  "surge_multiplier": 1.4,
  "fare_estimate": 17.50,
  "message": "Finding nearest driver..."
}
```

**Error responses:**
- `400 Bad Request` — invalid coordinates or missing fields
- `422 Unprocessable Entity` — rider already has an active pending request
- `503 Service Unavailable` — Pricing Service unreachable (falls back to multiplier=1.0)

### DELETE `/rides/:id`

Cancels a ride request if status is `pending` or `matched`.

**Response `200`:**
```json
{
  "ride_request_id": "uuid",
  "status": "cancelled"
}
```

### GET `/rides/:id`

Polls status of a ride or trip.

**Response `200` (pending):**
```json
{
  "ride_request_id": "uuid",
  "status": "pending"
}
```

**Response `200` (matched — trip created):**
```json
{
  "ride_request_id": "uuid",
  "status": "matched",
  "trip": {
    "trip_id": "uuid",
    "status": "accepted",
    "driver": {
      "name": "John Driver",
      "vehicle_type": "standard",
      "eta_seconds": 240
    },
    "fare_estimate": 17.50
  }
}
```

---

## Data Model

### PostgreSQL

```sql
CREATE TABLE riders (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name          TEXT NOT NULL,
    email         TEXT UNIQUE NOT NULL,
    password_hash TEXT NOT NULL,
    phone         TEXT,
    created_at    TIMESTAMPTZ DEFAULT NOW()
);

CREATE TABLE ride_requests (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    rider_id         UUID REFERENCES riders(id),
    status           TEXT NOT NULL DEFAULT 'pending',
    pickup_lat       DOUBLE PRECISION NOT NULL,
    pickup_lng       DOUBLE PRECISION NOT NULL,
    dropoff_lat      DOUBLE PRECISION NOT NULL,
    dropoff_lng      DOUBLE PRECISION NOT NULL,
    vehicle_type     TEXT DEFAULT 'standard',
    surge_multiplier NUMERIC(4,2),
    region_id        TEXT,
    requested_at     TIMESTAMPTZ DEFAULT NOW(),
    expires_at       TIMESTAMPTZ,
    metadata         JSONB DEFAULT '{}'
);
```

---

## Kafka Events Published

| Topic | Trigger | Key |
|---|---|---|
| `ride.requested` | Ride request submitted | `rider_id` |

**`ride.requested` payload:**
```json
{
  "ride_request_id": "uuid",
  "rider_id":        "uuid",
  "pickup_lat":      37.7749,
  "pickup_lng":      -122.4194,
  "dropoff_lat":     37.7899,
  "dropoff_lng":     -122.4094,
  "vehicle_type":    "standard",
  "surge_multiplier": 1.4,
  "region_id":       "9q8yy",
  "requested_at":    "2026-07-24T10:00:00Z",
  "expires_at":      "2026-07-24T10:05:00Z"
}
```

---

## Pricing Service Dependency

The ride request flow makes a **synchronous gRPC call** to the Pricing Service before publishing to Kafka. This is intentional: the rider should see the surge multiplier before the request is confirmed.

**Fallback behavior:**
- If Pricing Service is unavailable after 3 retries (500ms timeout): use `multiplier = 1.0` and log a warning.
- This prevents a single service failure from blocking all ride requests.

---

## Prometheus Metrics

```
geodispatch_ride_requests_total{status}       Counter
geodispatch_ride_cancellations_total          Counter
geodispatch_rider_registration_total          Counter
geodispatch_rider_login_total{result}         Counter
geodispatch_pricing_rpc_duration_seconds      Histogram
geodispatch_ride_request_duration_seconds     Histogram
```

---

## Scaling Considerations

- Rider Service is stateless — scales horizontally behind the API Gateway load balancer.
- The only synchronous dependency is the Pricing Service gRPC call. Use connection pooling and timeouts.
- At high volume, ride requests queue in Kafka — the Rider Service never waits for matching to complete.

---

## Failure Scenarios

| Scenario | Behavior |
|---|---|
| Pricing Service down | Fall back to 1.0x multiplier; proceed with ride request |
| Kafka unavailable | Ride request fails with 503; `ride_requests` row NOT inserted (atomic) |
| PostgreSQL down | Ride request fails with 503 |
| Rider submits duplicate request | Idempotency check: reject if rider has `pending` request |
