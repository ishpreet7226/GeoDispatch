# GeoDispatch

> A production-inspired distributed systems backend for real-time fleet dispatch.  
> Built to demonstrate the engineering depth expected at companies like Uber, Google, Amazon, and Databricks.

![CI](https://img.shields.io/github/actions/workflow/status/yourorg/geodispatch/ci.yml?label=CI)
![Go Version](https://img.shields.io/badge/go-1.23-blue)
![License](https://img.shields.io/badge/license-MIT-green)

---

## What Is GeoDispatch?

GeoDispatch is **not** a ride-sharing app. It is a backend engineering project that isolates and solves the hardest distributed systems problems embedded inside fleet-dispatch platforms:

- **Geospatial indexing at scale** — track thousands of moving drivers with sub-millisecond lookup
- **Atomic driver reservation** — distributed locking with Redis to prevent double-booking
- **Event-driven architecture** — Kafka-powered trip lifecycle with exactly-once semantics
- **Dynamic surge pricing** — rolling supply/demand algorithm with per-region granularity
- **Real-time notifications** — WebSocket push with multi-instance fan-out via Redis Pub/Sub
- **Full observability** — Prometheus metrics, Grafana dashboards, and Jaeger distributed tracing

---

## Quick Start

```bash
git clone https://github.com/ishpreet7226/GeoDispatch.git
cd GeoDispatch

# Copy environment config
cp .env.example .env

# Start all services
docker compose up -d

# Verify health
curl http://localhost:8080/healthz

# Open Grafana
open http://localhost:3000  # admin / admin
```

---

## Architecture

```
Clients (Driver/Rider)
        │
   [API Gateway :8080]
        │
   ┌────┴──────────────────────────────────┐
   │                                       │
[Driver Svc]  [Rider Svc]  [Trip Svc]  [Notification Svc]
   │               │            │              │
   └───────────────┴────────────┴──────────────┘
                           │
                    [Kafka Event Bus]
                           │
          ┌────────────────┼──────────────────┐
    [Matching Svc]   [Pricing Svc]    [Analytics Svc]
          │
    [Redis Cluster]          [PostgreSQL]
```

See [docs/architecture.md](docs/architecture.md) for the full Mermaid diagram and service-by-service breakdown.

---

## Key Engineering Highlights

| Concept | Implementation |
|---|---|
| Distributed Locking | Redis `SET NX EX` for atomic driver reservation |
| Geospatial Indexing | Redis GEO sorted set with O(log N) radius search |
| Event Sourcing | Kafka topics for every trip state transition |
| Exactly-Once Processing | Kafka idempotent producer + PostgreSQL `ON CONFLICT DO NOTHING` |
| Concurrency Safety | Optimistic locking with `version` column on `trips` table |
| Dynamic Pricing | Piecewise surge formula with 5-minute rolling demand window |
| Real-Time Push | WebSocket + Redis Pub/Sub multi-instance routing |

---

## Repository Structure

```
GeoDispatch/
├── backend/
│   ├── cmd/             # Service entry points
│   ├── internal/        # Private service logic
│   ├── pkg/             # Shared packages (auth, kafka, redis, metrics)
│   └── proto/           # Protobuf definitions
├── migrations/          # SQL migration files
├── configs/             # Prometheus, Grafana, environment files
├── deployments/docker/  # Dockerfiles per service
├── benchmarks/          # k6 load test scripts
├── tests/integration/   # Integration tests (testcontainers-go)
├── scripts/             # setup, seed, migrate helpers
└── docs/                # This documentation
```

---

## Benchmark Results

| Metric | Result | Target |
|---|---|---|
| Driver location update throughput | TBD | ≥ 5,000 updates/sec |
| Matching latency (p99) | TBD | < 500ms |
| Pricing gRPC call (p99) | TBD | < 5ms |
| Kafka consumer lag (peak) | TBD | < 500 messages |

*Benchmarks are run with k6. See [docs/benchmarks.md](docs/benchmarks.md).*

---

## Documentation

| Document | Description |
|---|---|
| [Architecture](docs/architecture.md) | Full system architecture and data flows |
| [System Overview](docs/system-overview.md) | Goals, requirements, constraints |
| [Database](docs/database.md) | PostgreSQL schema, Redis structures |
| [Matching Service](docs/matching-service.md) | Algorithm, locking, ETA |
| [Kafka](docs/kafka.md) | Topics, consumers, delivery guarantees |
| [Observability](docs/observability.md) | Metrics, dashboards, alerts |
| [Deployment](docs/deployment.md) | Docker Compose, environment config |
| [Benchmarks](docs/benchmarks.md) | k6 scenarios and results |
| [Roadmap](docs/roadmap.md) | Milestone progress tracker |

---

## Milestones

| # | Milestone | Status |
|---|---|---|
| 0 | Project Setup | ✅ |
| 1 | Driver Service | ✅ |
| 2 | Rider Service | ✅ |
| 3 | API Gateway | ✅ |
| 4 | Redis GEO | ✅ |
| 5 | Matching Service | ✅ |
| 6 | Trip Service | ✅ |
| 7 | Kafka Event Bus + Analytics | ✅ |
| 8 | Pricing Service + Surge Engine | ✅ |
| 9 | Observability (Prometheus, Grafana, Alerts) | ✅ |
| 10 | Load Testing (k6 benchmarks) | ✅ |
| 11 | Production Readiness + Deployment Polish | ✅ |

---

## Running Benchmarks

```bash
# Install k6
brew install k6

# Run the smoke test (CI-friendly, ~30 seconds)
k6 run benchmarks/smoke.js

# Run the full benchmark suite and save JSON results
./scripts/benchmark.sh

# Individual scenarios
k6 run benchmarks/driver_location_flood.js    # 1,000 VUs, 5 min
k6 run benchmarks/ride_request_burst.js       # 200 VUs, 3 min
k6 run benchmarks/concurrent_matching.js      # 200 VUs, 2 min
k6 run benchmarks/pricing_throughput.js       # 200 VUs, 1 min
```

---

## Observability Stack

| Tool | URL | Purpose |
|---|---|---|
| Grafana | http://localhost:3000 (admin/admin) | Dashboards: System Overview, Surge Pricing |
| Prometheus | http://localhost:9090 | Metrics scraping and alerting |
| Jaeger | http://localhost:16686 | Distributed trace visualization |

---

## Tech Stack

Go · PostgreSQL · Redis · Apache Kafka · Docker · Prometheus · Grafana · Jaeger · k6 · gRPC · WebSockets

---

## License

MIT