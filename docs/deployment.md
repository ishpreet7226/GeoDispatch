# Local Go service deployment

For the browser application use the [Render guide](render.md). These instructions apply to the separate Docker Compose profile.

## Startup

1. Start Docker Desktop in Linux container mode. Use Compose 2.24 or newer. Ensure ports 3101, 5432, 6379, 8080–8087, 9090, 9092, 29092 and 16686 are available.
2. Optionally copy `.env.example` to `.env` and replace development secrets. Use a URL-safe database password because the same value is interpolated into a connection URI. The Compose environment overrides host-only addresses with container DNS names. Keep all ports loopback-only.
3. Run `docker compose config -q` then `docker compose up -d --build`. The database volume persists between runs. Migration and Kafka topic creation jobs must exit successfully before the services start.
4. Inspect `docker compose ps -a` and `docker compose logs migrate kafka-init`. If a job failed, fix the cause before restarting. On a pre-existing database check for duplicate active requests and trips before applying migration 8.
5. Use `Invoke-RestMethod http://127.0.0.1:8080/healthz` in PowerShell. For service dependencies, query each service’s `/readyz`. The gateway liveness response does not verify a complete booking.

| Component | Local port | Function |
| --- | --- | --- |
| API gateway | 8080 | Public REST routes and WebSocket forwarding |
| Driver | 8081 | Registration, availability and location updates |
| Rider | 8082 | Registration, requests and cancellation |
| Matching | 8083 | Internal Redis candidate lookup and reservation |
| Pricing | 8084 | Demand-based pricing experiments |
| Trip | 8085 | Trip lifecycle and history |
| Notifications | 8086 | Event delivery to connected clients |
| Analytics | 8087 | Aggregate queries |
| PostgreSQL, Redis, Kafka | 5432, 6379, 29092 | Data, geospatial cache and events from the host |
| Prometheus, Grafana, Jaeger | 9090, 3101, 16686 | Local observability services |

The generic Dockerfile builds a Go health-check executable because the distroless runtime does not include a shell or wget. Kafka clients in containers use `kafka:9092`. Host clients use `localhost:29092`.

## WebSocket and trip checks

Driver and rider login return a bearer token. Use a client that can set the Authorization header. Connect driver location updates at `/ws/driver`, driver notifications at `/notifications/ws/driver` and rider notifications at `/ws/rider` on the gateway. Keep driver locations fresh. Submit a ride through `POST /rides`. The Go matcher automatically creates an accepted trip. Verify the driver can start and complete via `PATCH /trips/{id}/status`. A rider cancellation of an accepted request updates its trip and releases the reservation on the next driver heartbeat.

## Troubleshooting

- **Migration conflicts**. Back up the database and inspect the conflicting records. Do not mark a migration clean until you have inspected the schema. Never share this volume with the Render app.
- **Topic initialization**. Check Kafka readiness and that `scripts/kafka-setup.sh` has LF line endings. Topic creation is idempotent.
- **Stale images**. Rebuild with `docker compose up --build -d`. Inspect the affected service logs and readiness endpoint.
- **Shutdown**. Use `docker compose down` to preserve PostgreSQL data. Avoid volume removal unless the database is disposable.

This development stack uses plaintext infrastructure connections and includes internal management endpoints. It is intended for a local machine. The Go profile has independent currency and surge experiments. The browser journey is described in [web architecture](web-architecture.md).
