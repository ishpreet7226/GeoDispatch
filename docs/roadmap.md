# Roadmap

> Milestone progress tracker. Update status as milestones are completed.

---

## Status Legend

| Symbol | Meaning |
|---|---|
| ⬜ | Not started |
| 🔵 | In progress |
| ✅ | Complete |
| ❌ | Blocked |

---

## Milestones

| # | Milestone | Status | Est. Time | Details |
|---|---|---|---|---|
| 0 | Project Setup | ⬜ | 1–2 days | [01-project-setup.md](milestones/01-project-setup.md) |
| 1 | Driver Service | ⬜ | 3–4 days | [02-driver-service.md](milestones/02-driver-service.md) |
| 2 | Rider Service | ⬜ | 2–3 days | [03-rider-service.md](milestones/03-rider-service.md) |
| 3 | API Gateway | ⬜ | 2–3 days | [04-api-gateway.md](milestones/04-api-gateway.md) |
| 4 | Redis GEO Integration | ⬜ | 2–3 days | [05-redis-geo.md](milestones/05-redis-geo.md) |
| 5 | Matching Service | ⬜ | 4–5 days | [06-matching.md](milestones/06-matching.md) |
| 6 | Trip Service | ⬜ | 3–4 days | [07-trip-service.md](milestones/07-trip-service.md) |
| 7 | Kafka Integration | ⬜ | 3–4 days | [08-kafka.md](milestones/08-kafka.md) |
| 8 | Pricing Service | ⬜ | 2–3 days | [09-pricing.md](milestones/09-pricing.md) |
| 9 | Notification Service | ⬜ | 3–4 days | [10-notifications.md](milestones/10-notifications.md) |
| 10 | Observability | ⬜ | 2–3 days | [11-observability.md](milestones/11-observability.md) |
| 11 | Load Testing | ⬜ | 3–4 days | [12-load-testing.md](milestones/12-load-testing.md) |
| 12 | Deployment Polish | ⬜ | 3–4 days | [13-deployment.md](milestones/13-deployment.md) |

**Total estimate:** 33–46 days

---

## Milestone Dependency Graph

```mermaid
graph LR
    M0[M0: Project Setup] --> M1[M1: Driver Service]
    M0 --> M2[M2: Rider Service]
    M1 --> M3[M3: API Gateway]
    M2 --> M3
    M1 --> M4[M4: Redis GEO]
    M4 --> M5[M5: Matching]
    M2 --> M5
    M5 --> M6[M6: Trip Service]
    M5 --> M7[M7: Kafka]
    M6 --> M7
    M7 --> M8[M8: Pricing]
    M7 --> M9[M9: Notifications]
    M8 --> M10[M10: Observability]
    M9 --> M10
    M10 --> M11[M11: Load Testing]
    M11 --> M12[M12: Deployment]
```

---

## Key Completion Criteria (Summary)

| Milestone | Done When |
|---|---|
| M0 | `docker compose up` brings up all infra; `go test ./pkg/...` passes |
| M1 | 100 simulated drivers stream location updates without memory leaks |
| M2 | Rider submits ride request; appears in PostgreSQL and Kafka |
| M3 | All external endpoints route correctly through Gateway with JWT auth |
| M4 | `GEORADIUS` returns correct drivers in real time from WebSocket stream |
| M5 | Zero double-bookings across 1,000 concurrent matching scenarios |
| M6 | All valid trip state sequences completable without data corruption |
| M7 | All events flow through Kafka with correct ordering and exactly-once processing |
| M8 | Surge multiplier rises correctly under simulated demand; gRPC p99 < 5ms |
| M9 | Rider WebSocket receives `trip.created` within 1 second of matching |
| M10 | All dashboards populated; end-to-end Jaeger trace visible |
| M11 | System meets all NFRs under k6 load; results documented |
| M12 | Project deployable with one command; all docs complete; README polished |

---

## Future Work

See [future-work.md](future-work.md) for the post-v1 backlog.
