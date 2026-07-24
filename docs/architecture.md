# Architecture

> Full system architecture, service responsibilities, communication patterns, and data flows.

---

## System Architecture Diagram

```mermaid
graph TD
    subgraph Clients
        D[Driver Client<br/>WebSocket]
        R[Rider Client<br/>HTTP + WebSocket]
    end

    subgraph Edge
        GW[API Gateway<br/>:8080]
    end

    subgraph Services
        DS[Driver Service<br/>:8081]
        RS[Rider Service<br/>:8082]
        MS[Matching Service<br/>:8083]
        PS[Pricing Service<br/>:8084]
        TS[Trip Service<br/>:8085]
        NS[Notification Service<br/>:8086]
        AS[Analytics Service<br/>:8087]
    end

    subgraph Data Layer
        PG[(PostgreSQL)]
        RD[(Redis Cluster)]
        KF[Kafka Broker]
    end

    subgraph Observability
        PR[Prometheus]
        GR[Grafana]
        JP[Jaeger]
    end

    D -- WebSocket --> GW
    R -- HTTP / WS --> GW

    GW --> DS
    GW --> RS
    GW --> TS

    DS --> RD
    DS --> PG
    DS -- Publishes --> KF

    RS --> PS
    RS --> MS
    RS --> PG

    MS --> RD
    MS --> DS
    MS -- Publishes --> KF

    PS --> RD

    TS --> PG
    TS -- Publishes --> KF
    TS -- Consumes --> KF

    NS -- Consumes --> KF
    NS --> GW

    AS -- Consumes --> KF
    AS --> PG

    DS --> PR
    RS --> PR
    MS --> PR
    PS --> PR
    TS --> PR
    PR --> GR
    GW --> JP
```

---

## Service Responsibilities

| Service | Port | Core Responsibility |
|---|---|---|
| **API Gateway** | 8080 | JWT auth, routing, rate limiting, WebSocket upgrade |
| **Driver Service** | 8081 | Driver accounts, location ingestion, Redis GEO updates |
| **Rider Service** | 8082 | Rider accounts, ride request submission |
| **Matching Service** | 8083 | Geospatial search, distributed driver lock, match retry |
| **Pricing Service** | 8084 | Surge multiplier computation and gRPC serving |
| **Trip Service** | 8085 | Trip state machine, PostgreSQL persistence |
| **Notification Service** | 8086 | Kafka → WebSocket push for trip events |
| **Analytics Service** | 8087 | Event aggregation, historical metrics persistence |

---

## Communication Patterns

| Pattern | Used Between | Rationale |
|---|---|---|
| REST (HTTP/1.1) | External clients ↔ API Gateway | Standard, browser-compatible |
| gRPC (HTTP/2) | Services → Pricing Service; Rider Service → Matching | Typed, low-latency, synchronous internal calls |
| Kafka (async) | All services | Decoupled, durable, replayable event propagation |
| WebSocket | Driver/Rider ↔ API Gateway | Full-duplex persistent connection for real-time streams |
| Redis | All services | Distributed state: GEO index, locks, surge cache |

---

## Request Lifecycle — Ride Request End-to-End

```
Step  Actor               Action
──────────────────────────────────────────────────────────────
 1    Rider Client        POST /rides → API Gateway
 2    API Gateway         Validate JWT → route to Rider Service
 3    Rider Service       gRPC → Pricing Service: GetSurgeMultiplier(region_id)
 4    Pricing Service     Read Redis cache → return multiplier
 5    Rider Service       INSERT ride_requests → PostgreSQL
 6    Rider Service       Publish ride.requested → Kafka
 7    Rider Service       Return 202 Accepted + ride_request_id to client

 8    Matching Service    Consume ride.requested from Kafka
 9    Matching Service    GEORADIUS drivers:geo → top 10 nearest drivers
10    Matching Service    SET driver:<id>:lock NX EX 10 → acquire lock
11    Matching Service    HSET driver:<id> status reserved
12    Matching Service    Publish driver.reserved → Kafka

13    Trip Service        Consume driver.reserved
14    Trip Service        INSERT trips → PostgreSQL (ON CONFLICT DO NOTHING)
15    Trip Service        Publish trip.created → Kafka

16    Notification Svc    Consume trip.created
17    Notification Svc    Redis Pub/Sub → push to Driver + Rider WebSocket

18    Driver Client       Receives trip details, accepts trip
19    Driver Client       PATCH /trips/:id/status → Trip Service
20    Trip Service        UPDATE trips SET status='accepted', version=version+1
21    Trip Service        Publish trip.accepted → Kafka

22    Notification Svc    Consume trip.accepted → push to Rider WebSocket
```

---

## External vs. Internal APIs

### External APIs (through API Gateway)

All external requests require a `Authorization: Bearer <JWT>` header.

| Method | Path | Service |
|---|---|---|
| POST | `/auth/register` | Driver/Rider Service |
| POST | `/auth/login` | Driver/Rider Service |
| WS | `/ws/driver` | Driver Service |
| WS | `/ws/rider` | Notification Service |
| POST | `/rides` | Rider Service |
| GET | `/rides/:id` | Trip Service |
| PATCH | `/rides/:id/status` | Trip Service |
| GET | `/trips/history` | Trip Service |
| GET | `/healthz` | Gateway (self) |
| GET | `/metrics` | Gateway (Prometheus) |

### Internal APIs (service-to-service, not exposed externally)

| Interface | Type | Between |
|---|---|---|
| `GetSurgeMultiplier(region_id)` | gRPC | Rider Service → Pricing Service |
| `FindAndReserveDriver(...)` | gRPC (optional sync path) | Rider Service → Matching Service |
| `GetDriverStatus(driver_id)` | gRPC | Matching Service → Driver Service |

---

## Data Flow Diagram — Driver Location

```
Driver Client
    │
    │  WebSocket message: {type:"location", lat, lng}
    ▼
API Gateway
    │  Forwards raw message
    ▼
Driver Service
    ├─► GEOADD drivers:geo <lng> <lat> <driver_id>        [Redis]
    ├─► HSET driver:<id> lat lng last_seen status          [Redis]
    └─► Publish driver.location_updated (rate-limited)     [Kafka]
                │
                ▼
         Analytics Service
             Consume → aggregate regional density → PostgreSQL
```

---

## Data Flow Diagram — Surge Pricing

```
Pricing Service (background goroutine, every 30s)
    │
    ├─► SCARD region:drivers:<region>         → supply count    [Redis]
    ├─► ZCOUNT region:requests:<region> ...   → demand count    [Redis]
    │
    ├─► compute_surge(supply, demand, hour)   → multiplier
    │
    ├─► SET pricing:surge:<region> <multiplier> EX 60           [Redis]
    ├─► INSERT INTO pricing_history ...                          [PostgreSQL]
    └─► Publish pricing.updated                                  [Kafka]

Rider Service (on ride request)
    │
    └─► gRPC GetSurgeMultiplier(region_id)
             │
             └─► GET pricing:surge:<region>   [Redis — sub-ms]
```

---

## Failure Isolation

Each service is an independent process. A crash in one service does not cascade:

| Failure | Impact | Recovery |
|---|---|---|
| Driver Service crash | Connected drivers drop WebSocket | Clients reconnect (exp. backoff); Redis TTL expires stale entries |
| Matching Service crash | In-flight locks expire (10s TTL) | Kafka consumer resumes from last committed offset on restart |
| Trip Service crash | Kafka offset not committed | Event reprocessed; idempotent DB insert prevents duplicates |
| Redis unavailable | Pricing falls back to default 1.0x; matching pauses | Auto-recovery when Redis reconnects |
| Kafka broker down | Producers buffer; consumers pause | ISR replication ensures no data loss; resumes on recovery |
| PostgreSQL unavailable | Trip writes fail; ride history unavailable | Trip Service returns 503; Kafka events buffered for retry |
