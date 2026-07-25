package pricing

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/yourorg/geodispatch/pkg/metrics"
)

// Metrics holds the Prometheus instruments for the Pricing Service,
// as documented in docs/pricing-service.md and docs/observability.md.
type Metrics struct {
	surgeMultiplier     *prometheus.GaugeVec
	grpcRequestsTotal   *prometheus.CounterVec
	grpcDurationSeconds prometheus.Histogram
	redisCacheHit       prometheus.Counter
	redisCacheMiss      prometheus.Counter
	updateCycleDuration prometheus.Histogram
	activeRegions       prometheus.Gauge
}

// NewMetrics registers and returns Pricing Service Prometheus instruments.
func NewMetrics() *Metrics {
	return &Metrics{
		surgeMultiplier: promauto.NewGaugeVec(prometheus.GaugeOpts{
			Name: "geodispatch_surge_multiplier",
			Help: "Current surge multiplier per region",
		}, []string{"region_id"}),
		grpcRequestsTotal: metrics.NewCounter(
			"geodispatch_pricing_grpc_requests_total",
			"Total pricing gRPC/HTTP requests by status",
			[]string{"status"},
		),
		grpcDurationSeconds: metrics.NewHistogram(
			"geodispatch_pricing_grpc_duration_seconds",
			"Latency of pricing GetSurgeMultiplier calls",
			[]float64{0.0001, 0.0005, 0.001, 0.005, 0.01, 0.025, 0.05, 0.1},
		),
		redisCacheHit: metrics.NewCounter(
			"geodispatch_pricing_redis_cache_hit_total",
			"Total Redis cache hits for surge multiplier",
			nil,
		).WithLabelValues(),
		redisCacheMiss: metrics.NewCounter(
			"geodispatch_pricing_redis_cache_miss_total",
			"Total Redis cache misses for surge multiplier",
			nil,
		).WithLabelValues(),
		updateCycleDuration: metrics.NewHistogram(
			"geodispatch_pricing_update_cycle_duration_seconds",
			"Duration of each surge update cycle (all regions)",
			[]float64{0.1, 0.5, 1, 2, 5, 10, 30},
		),
		activeRegions: metrics.NewGauge(
			"geodispatch_pricing_active_regions",
			"Number of regions processed in the last update cycle",
		),
	}
}
