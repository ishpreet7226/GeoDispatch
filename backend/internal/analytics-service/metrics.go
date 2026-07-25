package analytics

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/yourorg/geodispatch/pkg/metrics"
)

// Metrics holds the Prometheus instruments documented in
// docs/analytics-service.md.
type Metrics struct {
	eventsProcessed *prometheus.CounterVec
}

// NewMetrics registers and returns the Analytics Service metrics.
func NewMetrics() *Metrics {
	return &Metrics{
		eventsProcessed: metrics.NewCounter(
			"geodispatch_analytics_events_processed_total",
			"Total Kafka events processed by the Analytics Service, by topic.",
			[]string{"topic"},
		),
	}
}
