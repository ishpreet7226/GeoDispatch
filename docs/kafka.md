# Kafka Architecture

> Topics, partitioning, consumer groups, delivery guarantees, and dead-letter queues.

---

## Why Kafka

GeoDispatch uses Kafka as the central event bus for all asynchronous communication between services. Key reasons:

1. **Durability** — events are persisted to disk; no message loss on consumer crash
2. **Replayability** — consumers can reprocess events from any offset (useful for Analytics and for crash recovery)
3. **Decoupling** — Matching Service doesn't know which services react to `driver.reserved`; it just publishes
4. **Consumer group scaling** — each Kafka partition is processed by exactly one consumer replica; scaling consumers = adding replicas
5. **Ordering guarantees** — events with the same partition key are ordered; trip events keyed by `trip_id` are always processed in sequence

---

## Topic Reference

| Topic | Partitions | Key | Retention | Description |
|---|---|---|---|---|
| `ride.requested` | 16 | `rider_id` | 24h | Rider submits a ride request |
| `ride.unmatched` | 4 | `ride_request_id` | 24h | No driver found |
| `driver.location_updated` | 32 | `driver_id` | 1h | Driver GPS heartbeat |
| `driver.reserved` | 16 | `driver_id` | 24h | Driver locked for a ride |
| `driver.status_changed` | 8 | `driver_id` | 24h | Online/offline toggle |
| `trip.created` | 16 | `trip_id` | 7d | Trip record created |
| `trip.accepted` | 16 | `trip_id` | 7d | Driver accepts |
| `trip.started` | 16 | `trip_id` | 7d | Trip begins |
| `trip.completed` | 16 | `trip_id` | 7d | Trip finished |
| `trip.cancelled` | 16 | `trip_id` | 7d | Trip cancelled |
| `pricing.updated` | 4 | `region_id` | 24h | Surge multiplier changed |

### Dead Letter Queues (DLQ)

| DLQ Topic | Source | Retention |
|---|---|---|
| `ride.requested.dlq` | `ride.requested` | 7d |
| `driver.reserved.dlq` | `driver.reserved` | 7d |
| `trip.created.dlq` | `trip.created` | 7d |

---

## Consumer Groups

| Consumer Group | Topics | Service |
|---|---|---|
| `matching-service-cg` | `ride.requested` | Matching Service |
| `trip-service-cg` | `driver.reserved` | Trip Service |
| `notification-service-cg` | `trip.*`, `ride.unmatched`, `driver.reserved` | Notification Service |
| `analytics-service-cg` | All topics | Analytics Service |
| `pricing-service-cg` | `ride.requested`, `driver.location_updated` | Pricing Service |

---

## Producer Configuration

```yaml
# All producers
acks:                       all          # Leader + all ISR must acknowledge
enable.idempotence:         true         # Prevent duplicate messages within a session
max.in.flight.requests:     1            # Required for ordering with idempotence
compression.type:           snappy       # CPU-efficient; good ratio for JSON payloads
linger.ms:                  5            # Batch for 5ms to improve throughput
batch.size:                 16384        # 16KB batch
retries:                    3
retry.backoff.ms:           100
```

---

## Consumer Configuration

```yaml
# All consumers
auto.offset.reset:          earliest     # Start from beginning if no committed offset
enable.auto.commit:         false        # Manual commit (exactly-once semantics)
max.poll.records:           500          # Batch size per poll
session.timeout.ms:         30000        # Dead after 30s without heartbeat
heartbeat.interval.ms:      3000         # Heartbeat every 3s
max.poll.interval.ms:       300000       # Processing timeout per batch
```

---

## Delivery Guarantees

### Exactly-Once (Trip State Transitions)

Used for: `driver.reserved` → Trip Service creating trip records.

Implementation:
1. **Producer side:** `enable.idempotence=true` ensures no duplicate produces within a session (sequence numbers per partition).
2. **Consumer side:** Manual offset commit, committed only after successful PostgreSQL write.
3. **Storage side:** `ON CONFLICT (ride_request_id) DO NOTHING` — reprocessing the same event is a no-op.

This combination achieves effectively exactly-once semantics without Kafka transactions (simpler, lower overhead).

### At-Least-Once (Notifications, Analytics)

Used for: all other consumers.

A duplicate notification (e.g., "trip created" pushed twice) is acceptable. Analytics uses `INSERT ... ON CONFLICT DO UPDATE` with idempotent aggregation.

---

## Partition Count Rationale

| Topic | Partitions | Reasoning |
|---|---|---|
| `driver.location_updated` | 32 | Highest throughput (~5,000 msg/s); more partitions = more parallel consumers |
| `ride.requested` | 16 | Moderate volume; ordering per rider required (same key = same partition) |
| `trip.*` | 16 | Moderate volume; ordering per trip required |
| `pricing.updated` | 4 | Low volume; few consumers needed |
| `ride.unmatched` | 4 | Low volume; analytics and notification consumers |

**Rule:** Partition count ≥ max desired consumer replicas. Partitions cannot be decreased after creation (only increased).

---

## Message Schema (Envelope)

All Kafka messages follow a standard envelope:

```json
{
  "event_id":   "uuid-v4",
  "event_type": "trip.created",
  "version":    "1.0",
  "timestamp":  "2026-07-24T10:00:00.000Z",
  "trace_id":   "otel-trace-id",
  "payload":    { ... }
}
```

`trace_id` is extracted from the OpenTelemetry context and embedded in the message header for cross-service trace propagation.

---

## Dead Letter Queue (DLQ) Flow

```
Consumer receives message
         │
         ▼
  Process message
         │
    ┌────┴────┐
  Success    Failure
    │            │
  Commit      Retry (up to 3 times)
  offset           │
               ┌────┴────┐
            Recoverable  Non-recoverable
               │              │
            Next retry    Publish to DLQ
                          with error metadata
```

**DLQ message format:**
```json
{
  "original_topic":   "ride.requested",
  "original_offset":  12345,
  "original_message": { ... },
  "error_type":       "ValidationError",
  "error_message":    "invalid coordinates",
  "failure_count":    3,
  "last_failed_at":   "2026-07-24T10:00:05Z"
}
```

**Alert:** `geodispatch_kafka_dlq_message_count > 0` fires immediately. Operator investigates and replays DLQ messages manually after fixing the root cause.

---

## Kafka Monitoring

```
geodispatch_kafka_messages_produced_total{topic}          Counter
geodispatch_kafka_messages_consumed_total{topic, group}   Counter
geodispatch_kafka_consumer_lag{topic, group, partition}   Gauge
geodispatch_kafka_produce_duration_seconds{topic}         Histogram
geodispatch_kafka_dlq_messages_total{topic}               Counter
```

**Key alert thresholds:**
- `consumer_lag{topic=~"trip.*"} > 500` for 5 minutes → Warning
- `consumer_lag{topic="ride.requested"} > 200` for 2 minutes → Warning
- `dlq_messages_total > 0` → Critical

---

## Local Development Setup

```bash
# Create all topics (via script)
./scripts/kafka-setup.sh

# Consume a topic for debugging
docker exec -it kafka kafka-console-consumer.sh \
  --bootstrap-server localhost:9092 \
  --topic trip.created \
  --from-beginning

# Check consumer group lag
docker exec -it kafka kafka-consumer-groups.sh \
  --bootstrap-server localhost:9092 \
  --describe --group trip-service-cg
```
