package matching

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/yourorg/geodispatch/pkg/metrics"
)

// Metrics holds the Prometheus metrics emitted by the Matching Service, per
// docs/matching-service.md.
type Metrics struct {
	matchLatency        prometheus.Histogram
	matchSuccess        prometheus.Counter
	matchFailure        prometheus.Counter
	retryTotal          *prometheus.CounterVec
	lockAcquisitionOK   prometheus.Counter
	lockAcquisitionFail prometheus.Counter
	georadiusDuration   prometheus.Histogram
	unmatchedRidesTotal prometheus.Counter
}

// NewMetrics registers and returns the Matching Service metrics.
func NewMetrics() *Metrics {
	return &Metrics{
		matchLatency: metrics.NewHistogram(
			"geodispatch_matching_latency_seconds",
			"Duration of a full FindAndReserveDriver call",
			[]float64{0.01, 0.05, 0.1, 0.5, 1, 2, 5, 10, 20},
		),
		matchSuccess: metrics.NewCounter(
			"geodispatch_matching_success_total",
			"Total number of ride requests successfully matched to a driver",
			nil,
		).WithLabelValues(),
		matchFailure: metrics.NewCounter(
			"geodispatch_matching_failure_total",
			"Total number of ride requests that failed to match",
			nil,
		).WithLabelValues(),
		retryTotal: metrics.NewCounter(
			"geodispatch_matching_retry_total",
			"Total number of matching retry attempts, by attempt number",
			[]string{"attempt"},
		),
		lockAcquisitionOK: metrics.NewCounter(
			"geodispatch_lock_acquisition_success_total",
			"Total number of successful driver lock acquisitions",
			nil,
		).WithLabelValues(),
		lockAcquisitionFail: metrics.NewCounter(
			"geodispatch_lock_acquisition_failure_total",
			"Total number of failed driver lock acquisitions (already held)",
			nil,
		).WithLabelValues(),
		georadiusDuration: metrics.NewHistogram(
			"geodispatch_georadius_duration_seconds",
			"Duration of Redis GEORADIUS candidate lookups",
			[]float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5},
		),
		unmatchedRidesTotal: metrics.NewCounter(
			"geodispatch_unmatched_rides_total",
			"Total number of ride requests unmatched after exhausting all retries",
			nil,
		).WithLabelValues(),
	}
}
