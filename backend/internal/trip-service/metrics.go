package trip

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/yourorg/geodispatch/pkg/metrics"
)

// Metrics holds the Prometheus metrics emitted by the Trip Service, per
// docs/trip-service.md.
type Metrics struct {
	tripsCreated            prometheus.Counter
	tripsCompleted          prometheus.Counter
	tripsCancelled          prometheus.Counter
	stateTransitions        *prometheus.CounterVec
	optimisticLockConflicts prometheus.Counter
	tripDuration            prometheus.Histogram
	fareAmount              prometheus.Histogram
}

// NewMetrics registers and returns the Trip Service metrics.
func NewMetrics() *Metrics {
	return &Metrics{
		tripsCreated: metrics.NewCounter(
			"geodispatch_trips_created_total",
			"Total number of trips created",
			nil,
		).WithLabelValues(),
		tripsCompleted: metrics.NewCounter(
			"geodispatch_trips_completed_total",
			"Total number of trips completed",
			nil,
		).WithLabelValues(),
		tripsCancelled: metrics.NewCounter(
			"geodispatch_trips_cancelled_total",
			"Total number of trips cancelled",
			nil,
		).WithLabelValues(),
		stateTransitions: metrics.NewCounter(
			"geodispatch_trip_state_transition_total",
			"Total number of trip state transitions, by from/to status",
			[]string{"from", "to"},
		),
		optimisticLockConflicts: metrics.NewCounter(
			"geodispatch_trip_optimistic_lock_conflict_total",
			"Total number of optimistic lock conflicts on trip status updates",
			nil,
		).WithLabelValues(),
		tripDuration: metrics.NewHistogram(
			"geodispatch_trip_duration_seconds",
			"Duration of completed trips from acceptance to completion",
			[]float64{60, 300, 600, 900, 1800, 3600},
		),
		fareAmount: metrics.NewHistogram(
			"geodispatch_trip_fare_amount",
			"Final fare amount of completed trips",
			[]float64{5, 10, 15, 20, 30, 50, 100, 250},
		),
	}
}
