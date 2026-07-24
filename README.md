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
| 0 | [Project Setup](docs/milestones/01-project-setup.md) | ⬜ |
| 1 | [Driver Service](docs/milestones/02-driver-service.md) | ⬜ |
| 2 | [Rider Service](docs/milestones/03-rider-service.md) | ⬜ |
| 3 | [API Gateway](docs/milestones/04-api-gateway.md) | ⬜ |
| 4 | [Redis GEO](docs/milestones/05-redis-geo.md) | ⬜ |
| 5 | [Matching Service](docs/milestones/06-matching.md) | ⬜ |
| 6 | [Trip Service](docs/milestones/07-trip-service.md) | ⬜ |
| 7 | [Kafka](docs/milestones/08-kafka.md) | ⬜ |
| 8 | [Pricing Service](docs/milestones/09-pricing.md) | ⬜ |
| 9 | [Notifications](docs/milestones/10-notifications.md) | ⬜ |
| 10 | [Observability](docs/milestones/11-observability.md) | ⬜ |
| 11 | [Load Testing](docs/milestones/12-load-testing.md) | ⬜ |
| 12 | [Deployment Polish](docs/milestones/13-deployment.md) | ⬜ |

---

## Tech Stack

Go · PostgreSQL · Redis · Apache Kafka · Docker · Prometheus · Grafana · Jaeger · k6 · gRPC · WebSockets

---

## License

MIT