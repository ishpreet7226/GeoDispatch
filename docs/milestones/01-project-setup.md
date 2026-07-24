# Milestone 01 — Project Setup

> Establish the development environment, CI pipeline, shared packages, and infrastructure skeleton before writing any domain logic.

---

## Objective

Create a stable, reproducible foundation that every subsequent milestone builds on. At the end of this milestone, the entire infrastructure (PostgreSQL, Redis, Kafka, Prometheus, Grafana, Jaeger) starts with a single command, all shared packages are tested, and CI runs on every push.

---

## Expected Outcome

- `docker compose up -d` brings up all infrastructure services healthy
- `go test ./pkg/...` passes (unit tests for shared packages)
- Database migrations run cleanly
- Prometheus scrapes placeholder `/metrics` endpoints
- Grafana UI is accessible at `http://localhost:3000`
- GitHub Actions CI passes on push

---

## Prerequisites

- Go 1.23+ installed locally
- Docker Desktop installed and running
- Git repository initialized (`git init` in `/GeoDispatch`)
- `.env.example` created (see environment section)

---

## Implementation Checklist

### Repository Structure

- [ ] Initialize Go module: `go mod init github.com/yourorg/geodispatch`
- [ ] Create `backend/` folder structure (see below)
- [ ] Create `configs/` folder for Prometheus, Grafana, alert rules
- [ ] Create `deployments/docker/` folder for Dockerfiles
- [ ] Create `migrations/` folder for SQL files
- [ ] Create `scripts/` folder for helper shell scripts
- [ ] Create `benchmarks/` folder (empty, populated in M12)
- [ ] Create `tests/integration/` folder (empty, populated per milestone)
- [ ] Create `docs/` folder (already complete)

### Shared Packages (`backend/pkg/`)

- [ ] `pkg/logger/` — Zap structured logger with JSON output, configurable log level
- [ ] `pkg/auth/` — JWT generation (`GenerateToken`) and validation (`ValidateToken`)
- [ ] `pkg/health/` — Liveness and readiness check handler
- [ ] `pkg/metrics/` — Prometheus registry setup, helper functions to register metrics
- [ ] `pkg/postgres/` — PostgreSQL connection pool setup via `pgxpool`
- [ ] `pkg/redis/` — Redis client setup via `go-redis/v9`
- [ ] `pkg/kafka/` — Generic Kafka producer and consumer wrappers
- [ ] `pkg/geo/` — Haversine distance, Geohash-5 region ID, ETA estimation
- [ ] `pkg/tracing/` — OpenTelemetry SDK initialization, OTLP exporter setup

### Infrastructure (Docker Compose)

- [ ] `docker-compose.yml` — full service definition (see [deployment.md](../deployment.md))
- [ ] `docker-compose.test.yml` — infrastructure-only version for integration tests
- [ ] `configs/prometheus.yml` — scrape config for all services
- [ ] `configs/alerts.yml` — alerting rules (copy from [observability.md](../observability.md))
- [ ] `configs/grafana/datasources/prometheus.yml` — auto-provision Prometheus datasource
- [ ] `configs/grafana/dashboards/` — placeholder dashboard JSON files

### Database Migrations

- [ ] `000001_create_drivers.up.sql` — `CREATE TABLE drivers`
- [ ] `000001_create_drivers.down.sql` — `DROP TABLE drivers`
- [ ] `000002_create_riders.up.sql`
- [ ] `000002_create_riders.down.sql`
- [ ] `000003_create_ride_requests.up.sql`
- [ ] `000003_create_ride_requests.down.sql`
- [ ] `000004_create_trips.up.sql`
- [ ] `000004_create_trips.down.sql`
- [ ] `000005_create_pricing_history.up.sql`
- [ ] `000005_create_pricing_history.down.sql`
- [ ] `000006_create_indexes.up.sql`
- [ ] `000006_create_indexes.down.sql`

### Scripts

- [ ] `scripts/migrate.sh` — wraps `golang-migrate` CLI for up/down/version
- [ ] `scripts/seed.sh` — inserts test drivers and riders into the DB
- [ ] `scripts/setup.sh` — installs CLI tools (migrate, k6, protoc, golangci-lint)
- [ ] `scripts/generate-proto.sh` — runs protoc for all `.proto` files
- [ ] `scripts/kafka-setup.sh` — creates all Kafka topics with correct partition counts
- [ ] `scripts/wait-healthy.sh` — waits for all Docker services to be healthy (used in CI)

### CI Pipeline

- [ ] `.github/workflows/ci.yml` — unit tests, lint, vet
- [ ] `.github/workflows/integration.yml` — integration tests with Docker services
- [ ] `.golangci.yml` — linter configuration
- [ ] `.env.example` — all required environment variables with descriptions

---

## Folders to Create

```
GeoDispatch/
├── backend/
│   ├── cmd/
│   │   └── .gitkeep
│   ├── internal/
│   │   └── .gitkeep
│   ├── pkg/
│   │   ├── auth/
│   │   ├── geo/
│   │   ├── health/
│   │   ├── kafka/
│   │   ├── logger/
│   │   ├── metrics/
│   │   ├── postgres/
│   │   ├── redis/
│   │   └── tracing/
│   └── proto/
│       └── .gitkeep
├── configs/
│   ├── grafana/
│   │   ├── datasources/
│   │   └── dashboards/
│   └── .gitkeep
├── deployments/
│   └── docker/
├── migrations/
├── benchmarks/
├── tests/
│   └── integration/
└── scripts/
```

---

## Files to Create

| File | Purpose |
|---|---|
| `backend/go.mod` | Go module definition |
| `backend/go.sum` | Dependency lock file |
| `docker-compose.yml` | Full service orchestration |
| `docker-compose.test.yml` | Infrastructure only (for CI) |
| `.env.example` | Environment variable template |
| `.github/workflows/ci.yml` | CI pipeline |
| `.golangci.yml` | Linter config |
| `configs/prometheus.yml` | Prometheus scrape config |
| `configs/alerts.yml` | Alerting rules |
| `migrations/000001_*.sql` through `000006_*.sql` | All schema files |
| `scripts/*.sh` | All helper scripts |
| `backend/pkg/**/*.go` | All shared package files |

---

## Key Interfaces

### `pkg/auth`
```go
type TokenClaims struct {
    UserID   string
    UserType string // "driver" | "rider"
    jwt.RegisteredClaims
}

func GenerateToken(userID, userType string, secret string, expiryHours int) (string, error)
func ValidateToken(tokenString, secret string) (*TokenClaims, error)
```

### `pkg/geo`
```go
func Haversine(lat1, lng1, lat2, lng2 float64) float64  // returns km
func GeohashRegion(lat, lng float64) string              // returns 5-char Geohash
func EstimateETA(distanceKm float64) int                 // returns seconds
```

### `pkg/kafka`
```go
type Producer interface {
    Publish(ctx context.Context, topic string, key string, value interface{}) error
    Close() error
}

type Consumer interface {
    Subscribe(topics []string) error
    Poll(ctx context.Context, handler MessageHandler) error
    CommitOffset(msg *Message) error
    Close() error
}

type MessageHandler func(ctx context.Context, msg *Message) error
```

### `pkg/health`
```go
type Checker interface {
    AddCheck(name string, check CheckFunc)
    LivenessHandler() http.HandlerFunc
    ReadinessHandler() http.HandlerFunc
}

type CheckFunc func(ctx context.Context) error
```

---

## Docker Updates

All infrastructure services added to `docker-compose.yml`:
- `postgres:16-alpine` with healthcheck
- `redis:7-alpine` with healthcheck
- `confluentinc/cp-zookeeper:7.5.0` with healthcheck
- `confluentinc/cp-kafka:7.5.0` with healthcheck (depends on zookeeper)
- `prom/prometheus:v2.45.0` with config mount
- `grafana/grafana:10.0.0` with auto-provisioning
- `jaegertracing/all-in-one:1.48` with OTLP ports

---

## Testing Checklist

- [ ] `docker compose up -d` completes with all containers `healthy`
- [ ] `docker compose ps` shows all services `Up`
- [ ] `curl http://localhost:9090/targets` — all Prometheus targets appear (may show DOWN, that's OK pre-services)
- [ ] `open http://localhost:3000` — Grafana loads with Prometheus datasource configured
- [ ] `open http://localhost:16686` — Jaeger UI loads
- [ ] `./scripts/migrate.sh up` — all 6 migrations apply without error
- [ ] `./scripts/migrate.sh version` — shows version 6
- [ ] `go test ./backend/pkg/...` — all unit tests pass
- [ ] `go vet ./backend/...` — no issues
- [ ] `golangci-lint run ./backend/...` — no warnings
- [ ] GitHub Actions CI job passes on push to `main`

---

## Completion Criteria

✅ Development environment is stable and reproducible.  
✅ Any team member can run `git clone` → `docker compose up` → `go test ./pkg/...` without additional setup.  
✅ All shared packages have unit tests passing with ≥ 80% coverage.  
✅ CI is green.

---

## Suggested Git Commit Message

```
feat: project foundation — infrastructure, shared packages, migrations, CI

- Docker Compose with PostgreSQL, Redis, Kafka, Prometheus, Grafana, Jaeger
- Go module setup with shared pkg/: auth, geo, kafka, redis, postgres, logger, metrics, tracing, health
- Database migrations 000001–000006 (drivers, riders, ride_requests, trips, pricing_history, indexes)
- Scripts: migrate, seed, setup, kafka-setup, generate-proto, wait-healthy
- GitHub Actions CI: unit tests, lint, vet

Closes #1
```

---

## Prompt for Claude Code

> **Use this prompt to implement Milestone 01 in full.**

---

You are implementing Milestone 01 (Project Setup) of GeoDispatch — a production-inspired distributed systems backend written in Go.

**Your task:** Create the complete project skeleton. Do NOT implement any business logic yet — only the foundation.

**Repository root:** `/Users/ishpreetsingh/Desktop/Projects/GeoDispatch`

---

### What to create:

**1. Go Module**

Create `backend/go.mod` with module name `github.com/yourorg/geodispatch`, Go 1.23.

Add these dependencies (use `go get`):
- `github.com/golang-jwt/jwt/v5`
- `github.com/jackc/pgx/v5`
- `github.com/redis/go-redis/v9`
- `github.com/confluentinc/confluent-kafka-go/v2/kafka`
- `github.com/mmcloughlin/geohash`
- `go.uber.org/zap`
- `github.com/prometheus/client_golang`
- `go.opentelemetry.io/otel`
- `go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc`
- `github.com/stretchr/testify`
- `google.golang.org/grpc`
- `google.golang.org/protobuf`

**2. Shared Packages in `backend/pkg/`**

Create these packages with proper Go interfaces and implementations:

- `pkg/auth/jwt.go` — `GenerateToken(userID, userType, secret string, expiryHours int) (string, error)` and `ValidateToken(token, secret string) (*TokenClaims, error)`. Use `github.com/golang-jwt/jwt/v5`. Claims: `UserID string`, `UserType string` ("driver" or "rider").

- `pkg/geo/geo.go` — `Haversine(lat1, lng1, lat2, lng2 float64) float64` (returns km), `GeohashRegion(lat, lng float64) string` (returns first 5 chars of geohash using `mmcloughlin/geohash`), `EstimateETA(distanceKm float64) int` (returns seconds: `distance / 25.0 * 3600 * 1.2`).

- `pkg/logger/logger.go` — Initialize Zap logger. `NewLogger(level string) (*zap.Logger, error)`. JSON format, writes to stdout. Use `LOG_LEVEL` env var defaulting to `INFO`.

- `pkg/metrics/metrics.go` — Initialize Prometheus default registry. Export `Handler() http.Handler` (wraps `promhttp.Handler()`). Also export `NewHistogram(name, help string, buckets []float64) prometheus.Histogram` and `NewCounter(name, help string, labels []string) *prometheus.CounterVec` helper functions.

- `pkg/postgres/postgres.go` — `NewPool(ctx context.Context, connURL string) (*pgxpool.Pool, error)`. Configure pool min/max connections from env vars (`PG_POOL_MIN`, `PG_POOL_MAX` defaulting to 2 and 10).

- `pkg/redis/redis.go` — `NewClient(addr string) *redis.Client`. Return configured `go-redis` client with sensible defaults (max retries=3, dial timeout=5s).

- `pkg/kafka/producer.go` — Wrap `confluent-kafka-go` producer. `NewProducer(brokers string) (*Producer, error)`. Method: `Publish(ctx context.Context, topic, key string, value []byte) error`.

- `pkg/kafka/consumer.go` — Wrap `confluent-kafka-go` consumer. `NewConsumer(brokers, groupID string, topics []string) (*Consumer, error)`. Method: `Poll(ctx context.Context, handler func(ctx context.Context, key, value []byte) error) error`. Manual offset commit after successful handler return.

- `pkg/health/health.go` — `NewChecker() *Checker`. Methods: `AddCheck(name string, fn func(ctx context.Context) error)`, `LivenessHandler() http.HandlerFunc` (always 200), `ReadinessHandler() http.HandlerFunc` (runs all checks, 200 if all pass, 503 if any fail, JSON body with check results).

- `pkg/tracing/tracing.go` — `InitTracer(ctx context.Context, serviceName, jaegerEndpoint string) (func(), error)`. Sets up OpenTelemetry with OTLP gRPC exporter to Jaeger. Returns a shutdown function.

**3. Unit Tests**

Write unit tests for:
- `pkg/auth`: test token generation, valid validation, expired token, invalid signature
- `pkg/geo`: test haversine (known lat/lng pairs), geohash (nearby points same region, far points different), ETA calculation
- `pkg/health`: test liveness always 200, readiness with passing check, readiness with failing check

**4. Docker Compose**

Create `docker-compose.yml` in the repo root with services:

- `postgres` (postgres:16-alpine): env `POSTGRES_DB=geodispatch`, `POSTGRES_USER=geodispatch`, `POSTGRES_PASSWORD=${POSTGRES_PASSWORD}`. Healthcheck: `pg_isready -U geodispatch`. Port `5432:5432`. Volume `postgres_data`.

- `redis` (redis:7-alpine): command `redis-server --maxmemory 512mb --maxmemory-policy allkeys-lru`. Healthcheck: `redis-cli ping`. Port `6379:6379`.

- `zookeeper` (confluentinc/cp-zookeeper:7.5.0): `ZOOKEEPER_CLIENT_PORT=2181`. Healthcheck: `nc -z localhost 2181`.

- `kafka` (confluentinc/cp-kafka:7.5.0): depends on zookeeper healthy. Env: `KAFKA_BROKER_ID=1`, `KAFKA_ZOOKEEPER_CONNECT=zookeeper:2181`, `KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://kafka:9092`, `KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=1`, `KAFKA_AUTO_CREATE_TOPICS_ENABLE=false`. Port `9092:9092`. Healthcheck: `kafka-topics --bootstrap-server localhost:9092 --list`.

- `jaeger` (jaegertracing/all-in-one:1.48): ports `16686:16686`, `4317:4317`, `4318:4318`.

- `prometheus` (prom/prometheus:v2.45.0): mounts `./configs/prometheus.yml:/etc/prometheus/prometheus.yml`. Port `9090:9090`.

- `grafana` (grafana/grafana:10.0.0): env `GF_SECURITY_ADMIN_PASSWORD=${GRAFANA_ADMIN_PASSWORD:-admin}`. Mounts datasources and dashboards from `./configs/grafana/`. Port `3000:3000`. Depends on prometheus.

Create `docker-compose.test.yml` with only: postgres, redis, zookeeper, kafka.

**5. Prometheus Config**

Create `configs/prometheus.yml` with global scrape interval 15s. Scrape jobs for gateway (:8080), driver-service (:8081), rider-service (:8082), matching-service (:8083), pricing-service (:8084), trip-service (:8085), notification-service (:8086), analytics-service (:8087).

**6. Grafana Auto-Provisioning**

Create `configs/grafana/datasources/prometheus.yml`:
```yaml
apiVersion: 1
datasources:
  - name: Prometheus
    type: prometheus
    url: http://prometheus:9090
    isDefault: true
```

**7. Database Migrations**

Create SQL files in `migrations/` for tables: drivers, riders, ride_requests, trips, pricing_history, and indexes. Full schema is in `/Users/ishpreetsingh/Desktop/Projects/GeoDispatch/docs/database.md`. Each table is a separate numbered migration pair (up/down).

**8. Scripts**

Create `scripts/migrate.sh`:
```bash
#!/bin/bash
set -e
source .env 2>/dev/null || true
migrate -path ./migrations -database "${POSTGRES_URL}" "$@"
```

Create `scripts/kafka-setup.sh` that creates all Kafka topics (listed in `/Users/ishpreetsingh/Desktop/Projects/GeoDispatch/docs/kafka.md`) using `kafka-topics --create`.

Create `scripts/wait-healthy.sh` that polls `docker compose ps` every 2 seconds until all containers show `healthy`.

Create `scripts/seed.sh` that inserts 10 test drivers and 5 test riders into PostgreSQL using `psql`.

**9. Environment File**

Create `.env.example` with all variables from `/Users/ishpreetsingh/Desktop/Projects/GeoDispatch/docs/deployment.md`.

**10. CI Pipeline**

Create `.github/workflows/ci.yml` with jobs:
- `unit-tests`: `go test -race -count=1 ./pkg/...`
- `lint`: `golangci-lint run ./...` and `go vet ./...`

Create `.golangci.yml` enabling: `gofmt`, `govet`, `errcheck`, `staticcheck`, `unused`, `misspell`.

---

### Constraints:
- No business logic or service handlers yet
- All packages must have at least one test file
- All scripts must be executable (`chmod +x`)
- `docker compose up -d` must succeed
- `go test ./backend/pkg/...` must pass
