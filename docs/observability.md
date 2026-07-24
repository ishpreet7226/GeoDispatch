# Observability

> Prometheus metrics, Grafana dashboards, distributed tracing, structured logging, health checks, and alerting.

---

## Overview

GeoDispatch is designed to be **observable by default**. Every service emits metrics, traces, and structured logs from the first milestone. Observability is not bolted on at the end.

```
Service → Prometheus /metrics endpoint
        → OpenTelemetry SDK (traces)
        → Structured JSON logs (stdout)

Prometheus → scrapes all /metrics endpoints
Grafana    → queries Prometheus, displays dashboards
Jaeger     → receives OTLP traces, displays trace timelines
```

---

## Prometheus Metrics

### Metric Naming Convention

```
geodispatch_<service>_<metric_name>{labels}
```

All metrics use the `geodispatch_` namespace prefix.

### Global Metrics (All Services)

```
# Request throughput and latency
geodispatch_http_requests_total{service, method, path, status_code}   Counter
geodispatch_http_request_duration_seconds{service, method, path}      Histogram

# gRPC
grpc_server_started_total{grpc_service, grpc_method}                  Counter
grpc_server_handled_total{grpc_service, grpc_method, grpc_code}       Counter
grpc_server_handling_seconds{grpc_service, grpc_method}               Histogram

# Go runtime (auto-collected by promhttp)
go_goroutines                        Gauge
go_memstats_alloc_bytes              Gauge
go_gc_duration_seconds               Histogram
```

### Driver Service

```
geodispatch_driver_active_connections              Gauge
geodispatch_driver_location_updates_total          Counter
geodispatch_driver_ws_messages_received_total      Counter
geodispatch_driver_heartbeat_timeout_total         Counter
geodispatch_driver_redis_geoadd_duration_seconds   Histogram
```

### Matching Service

```
geodispatch_matching_latency_seconds{attempt}      Histogram
geodispatch_matching_success_total                 Counter
geodispatch_matching_failure_total                 Counter
geodispatch_matching_retry_total{attempt_number}   Counter
geodispatch_lock_acquired_total                    Counter
geodispatch_lock_failed_total                      Counter
geodispatch_unmatched_rides_total                  Counter
```

### Trip Service

```
geodispatch_trips_created_total                    Counter
geodispatch_trips_completed_total                  Counter
geodispatch_trips_cancelled_total                  Counter
geodispatch_trip_state_transition_total{from, to}  Counter
geodispatch_optimistic_lock_conflict_total         Counter
geodispatch_trip_duration_seconds                  Histogram
geodispatch_trip_fare_amount_dollars               Histogram
```

### Pricing Service

```
geodispatch_surge_multiplier{region_id}            Gauge
geodispatch_pricing_grpc_requests_total{status}    Counter
geodispatch_pricing_grpc_duration_seconds          Histogram
geodispatch_pricing_redis_cache_hit_total          Counter
geodispatch_pricing_redis_cache_miss_total         Counter
geodispatch_pricing_active_regions                 Gauge
```

### Kafka (All Services)

```
geodispatch_kafka_messages_produced_total{topic}           Counter
geodispatch_kafka_messages_consumed_total{topic, group}    Counter
geodispatch_kafka_consumer_lag{topic, group, partition}    Gauge
geodispatch_kafka_produce_duration_seconds{topic}          Histogram
geodispatch_kafka_dlq_messages_total{source_topic}         Counter
```

---

## Prometheus Configuration

```yaml
# configs/prometheus.yml
global:
  scrape_interval:     15s
  evaluation_interval: 15s

rule_files:
  - "alerts.yml"

scrape_configs:
  - job_name: 'gateway'
    static_configs:
      - targets: ['gateway:8080']

  - job_name: 'driver-service'
    static_configs:
      - targets: ['driver-service:8081']

  - job_name: 'rider-service'
    static_configs:
      - targets: ['rider-service:8082']

  - job_name: 'matching-service'
    static_configs:
      - targets: ['matching-service:8083']

  - job_name: 'pricing-service'
    static_configs:
      - targets: ['pricing-service:8084']

  - job_name: 'trip-service'
    static_configs:
      - targets: ['trip-service:8085']

  - job_name: 'notification-service'
    static_configs:
      - targets: ['notification-service:8086']

  - job_name: 'analytics-service'
    static_configs:
      - targets: ['analytics-service:8087']

  - job_name: 'redis'
    static_configs:
      - targets: ['redis-exporter:9121']

  - job_name: 'kafka'
    static_configs:
      - targets: ['kafka-exporter:9308']

  - job_name: 'postgres'
    static_configs:
      - targets: ['postgres-exporter:9187']
```

---

## Grafana Dashboards

### Dashboard 1: System Overview

| Panel | Query | Type |
|---|---|---|
| Total RPS | `sum(rate(geodispatch_http_requests_total[1m]))` | Gauge |
| Error Rate | `rate(geodispatch_http_requests_total{status_code=~"5.."}[5m])` | Time series |
| Active Drivers | `geodispatch_driver_active_connections` | Gauge |
| Pending Requests | `geodispatch_pending_ride_requests` | Gauge |
| P99 HTTP Latency | `histogram_quantile(0.99, ...)` | Time series |

### Dashboard 2: Matching Performance

| Panel | Query | Type |
|---|---|---|
| Matching Latency P99 | `histogram_quantile(0.99, rate(geodispatch_matching_latency_seconds_bucket[5m]))` | Time series |
| Match Success Rate | `rate(geodispatch_matching_success_total[5m])` | Gauge |
| Retry Rate | `rate(geodispatch_matching_retry_total[5m])` | Time series |
| Unmatched Rides | `geodispatch_unmatched_rides_total` | Time series |
| Lock Contention | `rate(geodispatch_lock_failed_total[5m])` | Time series |

### Dashboard 3: Trip Lifecycle

| Panel | Type |
|---|---|
| Trips by Status (stacked) | Bar chart |
| Completion Rate | Gauge |
| Cancellation Rate by Stage | Pie chart |
| Average Trip Duration | Gauge |
| Fare Distribution | Histogram |

### Dashboard 4: Kafka Health

| Panel | Query | Type |
|---|---|---|
| Consumer Lag (trip-service) | `geodispatch_kafka_consumer_lag{group="trip-service-cg"}` | Time series |
| Consumer Lag (matching) | `geodispatch_kafka_consumer_lag{group="matching-service-cg"}` | Time series |
| Produce Rate | `rate(geodispatch_kafka_messages_produced_total[1m])` | Time series |
| DLQ Messages | `geodispatch_kafka_dlq_messages_total` | Gauge |

### Dashboard 5: Surge Pricing Heatmap

| Panel | Description |
|---|---|
| Surge by Region | Table sorted by multiplier desc |
| Multiplier over Time | Time series per top-5 regions |
| Supply vs. Demand | Dual-axis per region |

### Dashboard 6: Infrastructure Health

| Panel | Source |
|---|---|
| Redis Memory Usage | `redis_memory_used_bytes` |
| Redis Hit Rate | `redis_keyspace_hits / (hits + misses)` |
| PostgreSQL Connections | `pg_stat_database_numbackends` |
| Go Goroutine Count per Service | `go_goroutines` |
| GC Pause Time | `go_gc_duration_seconds` |

---

## Distributed Tracing (Jaeger + OpenTelemetry)

### Setup

```go
// pkg/tracing/otel.go
// Initialize OTLP exporter → Jaeger
tp := trace.NewTracerProvider(
    trace.WithBatcher(otlpExporter),
    trace.WithResource(resource.NewWithAttributes(
        semconv.ServiceNameKey.String(serviceName),
    )),
)
otel.SetTracerProvider(tp)
otel.SetTextMapPropagator(propagation.TraceContext{})
```

### Trace Propagation

- **HTTP requests:** `traceparent` header injected by OpenTelemetry HTTP middleware
- **gRPC calls:** Propagated via gRPC metadata using OpenTelemetry gRPC interceptors
- **Kafka messages:** `trace_id` embedded in message envelope JSON and Kafka message headers

### Example Trace: Full Ride Request

```
[span] gateway.route                             5ms
  └── [span] rider_service.create_ride_request   18ms
        ├── [span] pricing_service.GetSurge       3ms   (gRPC)
        │     └── [span] redis.GET               0.3ms
        ├── [span] postgres.insert_ride_request   8ms
        └── [span] kafka.produce.ride.requested   2ms

[span] matching_service.process_ride_requested   145ms  (async, new trace linked)
  ├── [span] redis.GEORADIUS                      4ms
  ├── [span] redis.HGETALL                        0.8ms (×3 candidates)
  ├── [span] redis.SET_NX (lock)                  0.3ms
  └── [span] kafka.produce.driver.reserved        2ms

[span] trip_service.create_trip                  25ms   (async, new trace linked)
  ├── [span] postgres.insert_trip                 12ms
  └── [span] kafka.produce.trip.created           2ms
```

---

## Structured Logging

```json
{
  "ts":              "2026-07-24T10:00:00.000Z",
  "level":           "INFO",
  "service":         "matching-service",
  "trace_id":        "4bf92f3577b34da6a3ce929d0e0e4736",
  "span_id":         "00f067aa0ba902b7",
  "driver_id":       "uuid",
  "ride_request_id": "uuid",
  "message":         "driver reserved successfully",
  "latency_ms":      12,
  "attempt":         1,
  "distance_km":     1.8
}
```

**Library:** `go.uber.org/zap` (structured, high-performance)  
**Levels:** DEBUG, INFO, WARN, ERROR  
**Output:** stdout → captured by Docker logging driver → `docker logs <container>`  
**Future:** Ship to Loki for aggregation and search

---

## Health Checks

Every service exposes two endpoints:

| Endpoint | Purpose | Check |
|---|---|---|
| `GET /healthz` | Liveness — is the process alive? | Returns 200 immediately |
| `GET /readyz` | Readiness — can it handle traffic? | Checks DB, Redis, Kafka connectivity |

**Readiness check logic:**
1. Ping Redis (`PING` command, expect `PONG`)
2. Ping PostgreSQL (`SELECT 1`, max 2s timeout)
3. Check Kafka producer is connected

If any check fails → `/readyz` returns `503 Service Unavailable`.

---

## Alerting Rules

```yaml
# configs/alerts.yml
groups:
  - name: geodispatch
    rules:

    - alert: HighMatchingLatency
      expr: histogram_quantile(0.99, rate(geodispatch_matching_latency_seconds_bucket[5m])) > 0.5
      for: 2m
      labels:
        severity: warning
      annotations:
        summary: "Matching P99 > 500ms"

    - alert: HighErrorRate
      expr: rate(geodispatch_http_requests_total{status_code=~"5.."}[5m]) > 0.01
      for: 5m
      labels:
        severity: critical

    - alert: KafkaConsumerLag
      expr: geodispatch_kafka_consumer_lag{group!="analytics-service-cg"} > 1000
      for: 5m
      labels:
        severity: warning

    - alert: DLQMessageReceived
      expr: increase(geodispatch_kafka_dlq_messages_total[1m]) > 0
      labels:
        severity: critical

    - alert: RedisMemoryHigh
      expr: redis_memory_used_bytes / redis_memory_max_bytes > 0.8
      for: 5m
      labels:
        severity: warning

    - alert: NoOnlineDrivers
      expr: geodispatch_driver_active_connections < 1
      for: 1m
      labels:
        severity: warning
```
