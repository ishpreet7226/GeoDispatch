# System Overview

> Problem statement, goals, requirements, and constraints for GeoDispatch.

---

## Problem Statement

Modern ride-dispatch platforms must coordinate thousands of moving agents (drivers) against a continuous stream of incoming requests (riders) — in real time, at scale, and with strong consistency guarantees.

A naive implementation — polling a single relational database, synchronous blocking assignment — collapses under moderate load. The engineering challenges are not in the business logic; they are in the distributed systems substrate beneath it.

GeoDispatch exists to implement and demonstrate those solutions correctly.

---

## Project Goals

Build a scalable backend capable of:

- Real-time driver location ingestion via WebSocket
- Geospatial nearest-driver search using Redis GEO
- Atomic driver reservation without double-booking
- Full trip lifecycle state machine with event sourcing
- Dynamic surge pricing based on supply/demand
- Real-time push notifications to drivers and riders
- Full observability: metrics, tracing, dashboards, alerting
- Load testing with quantified P95/P99 results

---

## Motivation

Most backend portfolio projects demonstrate CRUD skills. GeoDispatch targets the engineering problems that senior infrastructure engineers interview on:

| Interview Topic | How GeoDispatch Demonstrates It |
|---|---|
| Distributed locking | Redis `SET NX EX` for atomic driver reservation |
| Event-driven architecture | Kafka topics for every trip lifecycle event |
| Geospatial indexing | Redis GEO sorted set with O(log N) radius search |
| Concurrency control | Optimistic locking on trip state machine |
| Real-time streaming | WebSocket driver heartbeats at 5,000 updates/sec |
| Observability | Prometheus + Grafana + Jaeger across all services |
| Load testing | k6 with P95/P99 reporting and regression CI |
| Horizontal scaling | Stateless services + Kafka partition-based parallelism |

---

## Functional Requirements

| ID | Requirement |
|---|---|
| FR-01 | Drivers can register, authenticate, and toggle availability |
| FR-02 | Drivers continuously broadcast GPS coordinates via WebSocket |
| FR-03 | Riders can submit a ride request with pickup and dropoff coordinates |
| FR-04 | The system finds and assigns the nearest available driver within a configurable radius |
| FR-05 | A driver cannot be assigned to more than one active trip (no double-booking) |
| FR-06 | Ride requests expire if no driver is found within a configurable timeout |
| FR-07 | A trip progresses through a defined state machine: `requested → accepted → in_progress → completed / cancelled` |
| FR-08 | The system computes a dynamic surge pricing multiplier per geographic region |
| FR-09 | Drivers and riders receive real-time trip status updates via WebSocket |
| FR-10 | The system exposes Prometheus metrics for all key operations |

---

## Non-Functional Requirements

| Category | Target |
|---|---|
| Matching latency | p99 < 500ms under load |
| Location update throughput | ≥ 5,000 updates/sec |
| Availability | 99.9% (excluding planned maintenance) |
| Eventual consistency window | < 2 seconds for trip state propagation |
| Horizontal scalability | Linear throughput scaling with additional service replicas |
| Fault tolerance | No data loss on single-node failure |

---

## Scope

### In Scope

- Driver and Rider registration and JWT authentication
- Real-time GPS location ingestion and Redis GEO indexing
- Driver matching with distributed lock-based reservation
- Full trip lifecycle state machine (PostgreSQL + Kafka)
- Surge pricing computation with per-region rolling average
- Event-driven communication via Kafka
- Prometheus metrics and Grafana dashboards
- Distributed tracing via Jaeger + OpenTelemetry
- k6 load testing with quantified benchmark results
- Docker Compose single-command deployment

### Out of Scope

- Payment processing or financial transactions
- Mobile client applications
- Routed ETA (uses simplified speed model)
- Multi-region or multi-datacenter deployment
- Passenger ratings and reviews

---

## Key Engineering Challenges

### 1. Geospatial Fan-Out at Scale
Finding the nearest available driver in O(log N) time across thousands of moving entities using Redis GEO sorted sets — not a full table scan.

### 2. Atomic Driver Reservation
Preventing two concurrent ride requests from claiming the same driver using a Redis `SET NX EX` distributed mutex with automatic TTL expiry.

### 3. Exactly-Once Event Processing
Ensuring a `driver.reserved` event from Kafka creates exactly one trip record — even if the consumer crashes and reprocesses the event.

### 4. Dynamic Pricing with Low Staleness
Computing surge multipliers from a rolling 5-minute demand window without querying PostgreSQL on every ride request.

### 5. WebSocket Reliability at Scale
Managing 10,000+ long-lived WebSocket connections with heartbeat detection, reconnection, and multi-instance routing via Redis Pub/Sub.

### 6. End-to-End Observability
Correlating a single ride request across 5+ services using distributed trace context propagated through HTTP headers and Kafka message headers.

---

## Architecture Philosophy

Every design decision follows these principles:

1. **Services are stateless** — all shared state lives in Redis or PostgreSQL, never in service memory.
2. **Async by default** — services communicate via Kafka; synchronous gRPC is reserved for latency-sensitive, request-response operations.
3. **Fail safe** — locks expire automatically, consumers replay on crash, idempotent writes prevent duplicates.
4. **Observable by design** — every service emits Prometheus metrics and OpenTelemetry trace spans from day one.
5. **Simple before clever** — the simplest correct solution is chosen first; complexity is introduced only where the problem demands it.

---

## Future Improvements

- ML-based surge forecasting using historical demand data
- Route-aware ETA via OSRM or Google Maps Directions API
- Kubernetes Helm charts with HPA and Pod Disruption Budgets
- gRPC server-side streaming for trip update feeds
- CQRS read models for Analytics Service
- Multi-city sharding with independent pricing zones

See [future-work.md](future-work.md) for the full backlog.
