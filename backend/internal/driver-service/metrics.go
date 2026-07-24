package driver

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/yourorg/geodispatch/pkg/metrics"
)

// WSMetrics holds the Prometheus metrics emitted by the WebSocket gateway,
// per docs/driver-service.md.
type WSMetrics struct {
	activeConnections prometheus.Gauge
	locationUpdates   prometheus.Counter
	messagesReceived  prometheus.Counter
	heartbeatTimeouts prometheus.Counter
	geoAddDuration    prometheus.Histogram
}

// NewWSMetrics registers and returns the Prometheus metrics used by the
// WebSocket gateway.
func NewWSMetrics() *WSMetrics {
	return &WSMetrics{
		activeConnections: metrics.NewGauge(
			"geodispatch_driver_active_connections",
			"Number of currently connected driver WebSocket clients",
		),
		locationUpdates: metrics.NewCounter(
			"geodispatch_driver_location_updates_total",
			"Total number of driver location updates processed",
			nil,
		).WithLabelValues(),
		messagesReceived: metrics.NewCounter(
			"geodispatch_driver_ws_messages_received_total",
			"Total number of WebSocket messages received from drivers",
			nil,
		).WithLabelValues(),
		heartbeatTimeouts: metrics.NewCounter(
			"geodispatch_driver_heartbeat_timeout_total",
			"Total number of driver connections closed due to missed pong",
			nil,
		).WithLabelValues(),
		geoAddDuration: metrics.NewHistogram(
			"geodispatch_driver_redis_geoadd_duration_seconds",
			"Duration of Redis GEOADD + HSET calls for driver location updates",
			[]float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1},
		),
	}
}
