package notification

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/yourorg/geodispatch/pkg/metrics"
)

// WSMetrics holds the Prometheus metrics documented in
// docs/notification-service.md.
type WSMetrics struct {
	activeConnections    prometheus.Gauge
	messagesSent         prometheus.Counter
	messagesDropped      prometheus.Counter
	kafkaEventsProcessed *prometheus.CounterVec
	redisPubsubMessages  prometheus.Counter
}

// NewWSMetrics registers and returns the Notification Service metrics.
func NewWSMetrics() *WSMetrics {
	return &WSMetrics{
		activeConnections: metrics.NewGauge(
			"geodispatch_notification_connections_active",
			"Number of currently connected WebSocket clients",
		),
		messagesSent: metrics.NewCounter(
			"geodispatch_notification_messages_sent_total",
			"Total number of messages sent to WebSocket clients",
			nil,
		).WithLabelValues(),
		messagesDropped: metrics.NewCounter(
			"geodispatch_notification_messages_dropped_total",
			"Total number of messages dropped due to a full send buffer",
			nil,
		).WithLabelValues(),
		kafkaEventsProcessed: metrics.NewCounter(
			"geodispatch_notification_kafka_events_processed_total",
			"Total Kafka events processed by the Notification Service, by topic",
			[]string{"topic"},
		),
		redisPubsubMessages: metrics.NewCounter(
			"geodispatch_notification_redis_pubsub_messages_total",
			"Total number of messages relayed via Redis Pub/Sub",
			nil,
		).WithLabelValues(),
	}
}
