# Deployment

> Docker Compose setup, environment configuration, service startup order, and migration management.

---

## Quick Start

```bash
# Clone and configure
git clone https://github.com/yourorg/geodispatch.git
cd geodispatch
cp .env.example .env

# Start all services
docker compose up -d

# Check all services are healthy
docker compose ps

# Run database migrations
./scripts/migrate.sh up

# Seed test data
./scripts/seed.sh

# Open monitoring
open http://localhost:3000    # Grafana (admin/admin)
open http://localhost:16686   # Jaeger UI
open http://localhost:9090    # Prometheus
```

---

## Docker Compose Architecture

```
Infrastructure (starts first):
  postgres    → PostgreSQL 16
  redis       → Redis 7
  zookeeper   → Required by Kafka
  kafka       → Apache Kafka 3.6
  jaeger      → Jaeger all-in-one (tracing)

Services (wait for infrastructure via healthchecks):
  gateway             → :8080
  driver-service      → :8081
  rider-service       → :8082
  matching-service    → :8083
  pricing-service     → :8084
  trip-service        → :8085
  notification-service → :8086
  analytics-service   → :8087

Observability (starts after services):
  prometheus          → :9090
  grafana             → :3000
  redis-exporter      → :9121
  kafka-exporter      → :9308
  postgres-exporter   → :9187
```

### Service Startup Order

```
postgres ──► [ready] ──► matching-service
redis    ──► [ready] ──► driver-service
zookeeper ──► [ready] ──► kafka ──► [ready] ──► rider-service
                                              ──► trip-service
                                              ──► pricing-service
                                              ──► notification-service
                                              ──► analytics-service
                                              ──► gateway
```

All services use `healthcheck` + `depends_on: condition: service_healthy` to enforce this order.

---

## Docker Compose File Structure

```yaml
# docker-compose.yml (abbreviated)
version: "3.9"

services:

  postgres:
    image: postgres:16-alpine
    environment:
      POSTGRES_DB:       geodispatch
      POSTGRES_USER:     geodispatch
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD}
    volumes:
      - postgres_data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD", "pg_isready", "-U", "geodispatch"]
      interval: 5s
      timeout: 3s
      retries: 10
    ports:
      - "5432:5432"

  redis:
    image: redis:7-alpine
    command: redis-server --maxmemory 512mb --maxmemory-policy allkeys-lru
    healthcheck:
      test: ["CMD", "redis-cli", "ping"]
      interval: 5s
      timeout: 3s
      retries: 10
    ports:
      - "6379:6379"

  zookeeper:
    image: confluentinc/cp-zookeeper:7.5.0
    environment:
      ZOOKEEPER_CLIENT_PORT: 2181
    healthcheck:
      test: ["CMD", "nc", "-z", "localhost", "2181"]
      interval: 10s
      retries: 5

  kafka:
    image: confluentinc/cp-kafka:7.5.0
    depends_on:
      zookeeper:
        condition: service_healthy
    environment:
      KAFKA_BROKER_ID:                    1
      KAFKA_ZOOKEEPER_CONNECT:            zookeeper:2181
      KAFKA_ADVERTISED_LISTENERS:         PLAINTEXT://kafka:9092
      KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR: 1
      KAFKA_AUTO_CREATE_TOPICS_ENABLE:    "false"
    healthcheck:
      test: ["CMD", "kafka-topics", "--bootstrap-server", "localhost:9092", "--list"]
      interval: 15s
      retries: 10
    ports:
      - "9092:9092"

  gateway:
    build:
      context: ./backend
      dockerfile: ../deployments/docker/Dockerfile.gateway
    depends_on:
      postgres:
        condition: service_healthy
      redis:
        condition: service_healthy
      kafka:
        condition: service_healthy
    env_file: .env
    ports:
      - "8080:8080"

  # ... (similar for all other services)

  prometheus:
    image: prom/prometheus:v2.45.0
    volumes:
      - ./configs/prometheus.yml:/etc/prometheus/prometheus.yml
      - ./configs/alerts.yml:/etc/prometheus/alerts.yml
    ports:
      - "9090:9090"

  grafana:
    image: grafana/grafana:10.0.0
    environment:
      GF_SECURITY_ADMIN_PASSWORD: ${GRAFANA_ADMIN_PASSWORD:-admin}
    volumes:
      - ./configs/grafana/datasources:/etc/grafana/provisioning/datasources
      - ./configs/grafana/dashboards:/etc/grafana/provisioning/dashboards
    ports:
      - "3000:3000"
    depends_on:
      - prometheus

  jaeger:
    image: jaegertracing/all-in-one:1.48
    ports:
      - "16686:16686"   # UI
      - "4317:4317"     # OTLP gRPC
      - "4318:4318"     # OTLP HTTP

volumes:
  postgres_data:
```

---

## Environment Variables

Copy `.env.example` to `.env` and fill in values.

### Required Variables

```env
# PostgreSQL
POSTGRES_URL=postgres://geodispatch:${POSTGRES_PASSWORD}@postgres:5432/geodispatch
POSTGRES_PASSWORD=changeme_in_production

# Redis
REDIS_ADDR=redis:6379

# Kafka
KAFKA_BROKERS=kafka:9092

# JWT
JWT_SECRET=your-strong-secret-min-32-chars
JWT_EXPIRY_HOURS=24

# Grafana
GRAFANA_ADMIN_PASSWORD=admin
```

### Service Tuning Variables

```env
# Matching
MATCHING_INITIAL_RADIUS_KM=2.0
MATCHING_RADIUS_MULTIPLIER=1.5
MATCHING_MAX_RETRIES=3
MATCHING_RETRY_DELAY_SECONDS=5

# Pricing
SURGE_UPDATE_INTERVAL_SECONDS=30
SURGE_DEMAND_WINDOW_MINUTES=5
SURGE_MAX_MULTIPLIER=3.5

# WebSocket
HEARTBEAT_INTERVAL_SECONDS=15
HEARTBEAT_TIMEOUT_SECONDS=10
DRIVER_REDIS_TTL_SECONDS=60

# Observability
JAEGER_ENDPOINT=http://jaeger:4317
LOG_LEVEL=INFO    # DEBUG | INFO | WARN | ERROR

# Development
FAULT_INJECTION_RATE=0.0    # 0.0 = disabled; 0.01 = 1% failure rate
```

---

## Dockerfile (Multi-Stage Build)

All services use the same multi-stage build pattern:

```dockerfile
# deployments/docker/Dockerfile.gateway

# Stage 1: Build
FROM golang:1.23-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /gateway ./cmd/gateway

# Stage 2: Runtime (minimal image)
FROM gcr.io/distroless/static:nonroot
COPY --from=builder /gateway /gateway
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/gateway"]
```

**Final image size:** ~15–20MB. No shell, no package manager, minimal attack surface.

---

## Database Migrations

### Migration File Naming

```
migrations/
  000001_create_drivers.up.sql
  000001_create_drivers.down.sql
  000002_create_riders.up.sql
  ...
  000006_create_indexes.up.sql
  000006_create_indexes.down.sql
```

### Running Migrations

```bash
# Apply all pending migrations
./scripts/migrate.sh up

# Roll back one migration
./scripts/migrate.sh down

# Check migration version
./scripts/migrate.sh version
```

`scripts/migrate.sh` uses `golang-migrate` CLI:
```bash
migrate -path ./migrations \
        -database "${POSTGRES_URL}" \
        up
```

### Migration Best Practices

- Each migration is a single atomic DDL operation
- Down migrations always undo the corresponding up migration exactly
- Migrations run in CI before integration tests
- In production: run migrations as a separate Kubernetes Job before rolling out service

---

## Development Utilities

```bash
# Tail all service logs
docker compose logs -f

# Tail a specific service
docker compose logs -f matching-service

# Restart a single service (after code change)
docker compose up -d --build matching-service

# Open a psql shell
docker exec -it geodispatch-postgres-1 psql -U geodispatch geodispatch

# Open a Redis CLI
docker exec -it geodispatch-redis-1 redis-cli

# Run unit tests
cd backend && go test ./...

# Run integration tests (requires docker compose up)
cd backend && go test -tags=integration ./tests/integration/...

# Run a k6 benchmark
k6 run benchmarks/ride_request_burst.js
```

---

## Kubernetes Migration Path (Future)

When scaling beyond Docker Compose:

1. Create Helm charts in `deployments/helm/geodispatch/`
2. One chart per service with configurable replicas
3. Add Horizontal Pod Autoscaler on custom metrics (active WS connections, Kafka lag)
4. Pod Disruption Budgets: minimum 1 replica during rolling updates
5. Secrets: Kubernetes Secrets + external-secrets-operator (from Vault)
6. Persistent Volumes for PostgreSQL and Kafka data
7. Ingress controller (nginx or Istio gateway) replacing API Gateway's routing role
8. Service mesh (Istio/Linkerd) for mTLS and circuit breaking
