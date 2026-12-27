#!/usr/bin/env bash
# Creates all Kafka topics (and their DLQs) documented in docs/kafka.md.
set -euo pipefail

BROKER="${KAFKA_BROKER:-localhost:9092}"
CONTAINER="${KAFKA_CONTAINER:-geodispatch-kafka}"

topics() {
  if [[ "${KAFKA_LOCAL_CLI:-0}" == "1" ]]; then
    kafka-topics --bootstrap-server "$BROKER" "$@"
  else
    docker exec "$CONTAINER" kafka-topics --bootstrap-server "$BROKER" "$@"
  fi
}

create_topic() {
  local name="$1" partitions="$2" retention_ms="$3"
  topics \
    --create --if-not-exists \
    --topic "$name" \
    --partitions "$partitions" \
    --replication-factor 1 \
    --config "retention.ms=$retention_ms"
}

DAY=86400000
HOUR=3600000
WEEK=604800000

create_topic "ride.requested"           16 "$DAY"
create_topic "ride.unmatched"           4  "$DAY"
create_topic "driver.location_updated"  32 "$HOUR"
create_topic "driver.reserved"          16 "$DAY"
create_topic "driver.status_changed"    8  "$DAY"
create_topic "trip.created"             16 "$WEEK"
create_topic "trip.accepted"            16 "$WEEK"
create_topic "trip.started"             16 "$WEEK"
create_topic "trip.completed"           16 "$WEEK"
create_topic "trip.cancelled"           16 "$WEEK"
create_topic "pricing.updated"          4  "$DAY"

create_topic "ride.requested.dlq"    4 "$WEEK"
create_topic "driver.reserved.dlq"   4 "$WEEK"
create_topic "trip.created.dlq"      4 "$WEEK"

echo "All topics created."
topics --list
