# Future Work

> Post-v1 improvements, research directions, and production upgrade paths.

---

## Priority 1 — Engineering Depth (High Impact)

### Routed ETA (OSRM Integration)
- Replace the simplified speed-model ETA with actual routed ETA via OSRM or Google Maps Directions API
- Expose ETA as part of `MatchSuccess` gRPC response and `trip.created` Kafka event
- Benchmark: compare routing API latency vs. current haversine estimation

### gRPC Server-Side Streaming for Trip Updates
- Replace WebSocket Notification Service with gRPC streaming
- Rider/Driver clients subscribe to a trip stream: `rpc WatchTrip(TripRequest) returns (stream TripEvent)`
- Better for server-to-server use cases; keeps WebSocket for browser clients

### CQRS for Analytics
- Separate write and read models for the Analytics Service
- Write model: Kafka consumer → normalized event storage
- Read model: pre-aggregated views for Grafana queries
- Reduces read latency for dashboard queries at scale

### ML-Based Surge Forecasting
- Train a time-series model (e.g., Prophet or LSTM) on historical pricing_history data
- Predict demand 15–30 minutes ahead and proactively adjust surge
- Use predicted surge to send driver incentives via Notification Service

---

## Priority 2 — Production Readiness

### Kubernetes Helm Charts
- Create Helm chart per service in `deployments/helm/`
- Configure HPA on custom metrics:
  - Driver Service: `geodispatch_driver_active_connections`
  - Matching Service: `kafka_consumer_lag{group="matching-service-cg"}`
- Pod Disruption Budgets: minimum 1 replica during rolling updates
- ReadinessGates for WebSocket drain before pod shutdown

### Service Mesh (Istio/Linkerd)
- Replace manual mTLS with service mesh-managed TLS
- Circuit breaking: automatic 503 on upstream failure (replaces manual fallback logic)
- Traffic management: canary deployments, A/B routing, traffic mirroring
- Distributed tracing: automatic span injection without code changes

### Secrets Management (Vault)
- Replace environment variable secrets with HashiCorp Vault
- Use Vault Agent Sidecar for automatic secret injection
- Rotate JWT signing keys on schedule without service restart

### Multi-Region Deployment
- Deploy to two geographic regions (e.g., us-east, us-west)
- Kafka MirrorMaker 2 for cross-region topic replication
- PostgreSQL: active-passive replication with pglogical
- Geo-aware load balancing: route rider requests to nearest region

---

## Priority 3 — Feature Completeness

### Driver Incentive System
- Surge bonus calculation: drivers earn extra per trip in surge regions
- Notify drivers of surge regions via WebSocket push
- Track and display earnings history

### Passenger Ratings
- Post-trip: rider rates driver (1–5 stars), driver rates rider
- Average rating stored on `drivers` and `riders` tables
- Matching Service can filter by minimum driver rating

### Vehicle Categories
- Expand from `standard` to: `xl`, `comfort`, `electric`, `shared`
- Separate pricing tiers and surge multipliers per vehicle type
- Regional vehicle availability tracking

### Trip Pooling (Shared Rides)
- Rider can opt into shared ride for lower fare
- Matching algorithm finds compatible routes within a 1km pickup deviation
- Requires route-awareness (OSRM dependency)

---

## Priority 4 — Developer Experience

### API Versioning
- Version all external APIs: `/v1/rides`, `/v2/rides`
- Semantic versioning for Protobuf definitions
- Deprecation headers and sunset dates for old endpoints

### Admin Dashboard
- Internal web UI (or Grafana-based) for:
  - Driver management (force offline, view location)
  - Trip management (force cancel, override status)
  - Pricing override (temporarily set a region's multiplier)
  - DLQ message viewer and replay UI

### Event Replay Tool
- CLI tool that reads events from Kafka and replays them against a test environment
- Useful for debugging: "replay this production event in staging to reproduce a bug"

### OpenAPI Specification
- Generate OpenAPI 3.0 spec from Go types (using swaggo or oapi-codegen)
- Serve interactive Swagger UI at `/docs`
- Generate client SDKs from spec

---

## Research Directions

### Conflict-Free Replicated Data Types (CRDTs) for Driver State
- Current driver state uses Redis Hash with TTL (last-write-wins)
- CRDT approach: use a grow-only set for driver location history, convergent state across replicas
- Trade-off: higher complexity, lower conflict probability

### Consistent Hashing for Driver Sharding
- Instead of regional key prefix for Redis GEO sharding, use consistent hashing
- Better load distribution when regions have uneven driver density
- Library: `github.com/stathat/consistent`

### Locality-Sensitive Hashing for Approximate Matching
- At extreme scale (1M+ drivers), GEORADIUS across all drivers may be slow
- LSH pre-filters candidates to a geographic bucket before exact distance computation
- Research direction only — not needed at current project scale
