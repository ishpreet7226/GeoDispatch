# gRPC

> Protobuf definitions, service contracts, and internal API design for GeoDispatch.

---

## Why gRPC for Internal APIs

GeoDispatch uses gRPC for **synchronous, latency-sensitive** service-to-service calls:

| Benefit | Relevance |
|---|---|
| Strongly typed Protobuf contracts | Self-documenting; catches schema mismatches at compile time |
| HTTP/2 multiplexing | Multiple concurrent requests over one connection; lower overhead than HTTP/1.1 |
| Built-in deadline propagation | Context cancellation flows naturally through `ctx` |
| Code generation | Client and server stubs generated; no hand-written HTTP client code |
| Native Go support | `google.golang.org/grpc` is mature and performant |

gRPC is only used where **request-response** and **low latency** are both required. Async, decoupled communication uses Kafka.

---

## Service Contracts

### PricingService

Used by: **Rider Service** → **Pricing Service**

```protobuf
syntax = "proto3";
package pricing.v1;
option go_package = "github.com/yourorg/geodispatch/proto/pricing";

service PricingService {
  // Returns current surge multiplier for a geographic region.
  rpc GetSurgeMultiplier (SurgeRequest) returns (SurgeResponse);

  // Returns full pricing breakdown for a region.
  rpc GetRegionPricing (RegionRequest) returns (RegionPricingResponse);
}

message SurgeRequest {
  string region_id = 1;   // Geohash-5 cell ID
}

message SurgeResponse {
  double multiplier    = 1;  // e.g., 1.4
  double base_fare     = 2;  // fixed flag fall, e.g., 2.50
  int64  computed_at   = 3;  // Unix timestamp of last computation
  bool   is_peak_hour  = 4;
  bool   is_cached     = 5;  // true if served from Redis cache
}

message RegionRequest {
  string region_id = 1;
}

message RegionPricingResponse {
  string region_id     = 1;
  double multiplier    = 2;
  int32  driver_count  = 3;
  int32  request_count = 4;
  double demand_ratio  = 5;
  int64  computed_at   = 6;
}
```

**Timeout:** 500ms (configured in Rider Service gRPC client).  
**Retry:** 3 attempts with 100ms backoff. After 3 failures, fall back to 1.0x multiplier.

---

### DriverService (Internal)

Used by: **Matching Service** → **Driver Service**

```protobuf
syntax = "proto3";
package driver.v1;
option go_package = "github.com/yourorg/geodispatch/proto/driver";

service DriverService {
  // Returns current status and location of a driver.
  // Used by Matching Service to verify availability before locking.
  rpc GetDriverStatus (GetDriverStatusRequest) returns (DriverStatusResponse);
}

message GetDriverStatusRequest {
  string driver_id = 1;
}

message DriverStatusResponse {
  string driver_id  = 1;
  string status     = 2;  // online | offline | reserved | in_trip
  double lat        = 3;
  double lng        = 4;
  int64  last_seen  = 5;  // Unix timestamp
  string trip_id    = 6;  // empty if not in trip
}
```

**Note:** In practice, Matching Service reads driver status directly from Redis (`HGETALL driver:<id>`) to avoid the gRPC overhead during the hot matching path. This gRPC endpoint is provided for non-latency-sensitive use cases (e.g., admin dashboards, debugging).

---

### MatchingService (Optional Sync Path)

Used by: **Rider Service** → **Matching Service** (only when synchronous matching is preferred over event-driven)

```protobuf
syntax = "proto3";
package matching.v1;
option go_package = "github.com/yourorg/geodispatch/proto/matching";

service MatchingService {
  // Finds and atomically reserves the nearest available driver.
  // Returns immediately with matched driver or error.
  rpc FindAndReserveDriver (MatchRequest) returns (MatchResponse);
}

message MatchRequest {
  string ride_request_id = 1;
  double pickup_lat      = 2;
  double pickup_lng      = 3;
  double radius_km       = 4;
  string vehicle_type    = 5;
}

message MatchResponse {
  oneof result {
    MatchSuccess success = 1;
    MatchFailure failure = 2;
  }
}

message MatchSuccess {
  string driver_id    = 1;
  int32  eta_seconds  = 2;
  double distance_km  = 3;
}

message MatchFailure {
  string reason = 1;  // "no_driver_available" | "timeout" | "internal_error"
}
```

**Default:** GeoDispatch uses the async Kafka-based matching path. This gRPC endpoint provides a synchronous alternative for scenarios where the rider client needs an immediate response.

---

## Proto File Organization

```
backend/proto/
  pricing/
    pricing.proto
    pricing.pb.go           (generated)
    pricing_grpc.pb.go      (generated)
  driver/
    driver.proto
    driver.pb.go
    driver_grpc.pb.go
  matching/
    matching.proto
    matching.pb.go
    matching_grpc.pb.go
```

---

## Code Generation

```bash
# Install dependencies (once)
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest

# Regenerate all protos
./scripts/generate-proto.sh

# Contents of generate-proto.sh:
# protoc --go_out=. --go-grpc_out=. backend/proto/pricing/pricing.proto
# protoc --go_out=. --go-grpc_out=. backend/proto/driver/driver.proto
# protoc --go_out=. --go-grpc_out=. backend/proto/matching/matching.proto
```

---

## Client Configuration

```go
// Example: Rider Service creating a Pricing Service gRPC client
conn, err := grpc.Dial(
    pricingServiceAddr,
    grpc.WithTransportCredentials(insecure.NewCredentials()),  // TLS in production
    grpc.WithDefaultCallOptions(
        grpc.WaitForReady(true),
    ),
    grpc.WithKeepaliveParams(keepalive.ClientParameters{
        Time:                10 * time.Second,
        Timeout:             3 * time.Second,
        PermitWithoutStream: true,
    }),
)
```

---

## Observability

All gRPC calls are traced automatically via OpenTelemetry gRPC interceptors:

```go
grpc.WithUnaryInterceptor(otelgrpc.UnaryClientInterceptor())
grpc.WithStreamInterceptor(otelgrpc.StreamClientInterceptor())
```

Prometheus metrics for gRPC are exported via `go-grpc-prometheus`:

```
grpc_client_started_total{grpc_method, grpc_service}
grpc_client_handled_total{grpc_code, grpc_method}
grpc_client_handling_seconds{grpc_method}
```
