// Package analytics implements the Analytics Service: Kafka consumption of
// all topics, aggregation into 5-minute windows, and a read-only REST API
// for dashboards, per docs/analytics-service.md.
package analytics

import "time"

// windowSize is the aggregation bucket width used for trip_metrics and
// demand_snapshots, per docs/analytics-service.md.
const windowSize = 5 * time.Minute

// defaultRegion is used when an event does not carry a region_id, since no
// upstream service currently assigns one.
const defaultRegion = "default"

// windowStart truncates t to the start of its 5-minute bucket.
func windowStart(t time.Time) time.Time {
	return t.UTC().Truncate(windowSize)
}

// TripMetricsDelta is an incremental update applied to a single
// (window, region) trip_metrics row via upsert.
type TripMetricsDelta struct {
	WindowStart     time.Time
	RegionID        string
	TripsRequested  int
	TripsMatched    int
	TripsCompleted  int
	TripsCancelled  int
	MatchingMsSum   float64
	MatchingMsCount int
	FareSum         float64
	FareCount       int
}

// Summary is the response for GET /analytics/summary.
type Summary struct {
	Period               string  `json:"period"`
	TripsCompleted       int     `json:"trips_completed"`
	TripsCancelled       int     `json:"trips_cancelled"`
	ConversionRate       float64 `json:"conversion_rate"`
	AvgMatchingLatencyMS float64 `json:"avg_matching_latency_ms"`
	P99MatchingLatencyMS float64 `json:"p99_matching_latency_ms"`
	AvgFare              float64 `json:"avg_fare"`
	PeakSurgeMultiplier  float64 `json:"peak_surge_multiplier"`
	ActiveRegions        int     `json:"active_regions"`
}

// SurgeHistoryEntry is one row of GET /analytics/regions/:id/surge-history.
type SurgeHistoryEntry struct {
	RecordedAt      time.Time `json:"recorded_at"`
	SurgeMultiplier float64   `json:"surge_multiplier"`
}

// MatchingLatency is the response for GET /analytics/matching-latency.
type MatchingLatency struct {
	AvgMS float64 `json:"avg_ms"`
	P95MS float64 `json:"p95_ms"`
}

// TripVolumePoint is one bucket of GET /analytics/trips/volume.
type TripVolumePoint struct {
	WindowStart    time.Time `json:"window_start"`
	TripsRequested int       `json:"trips_requested"`
	TripsCompleted int       `json:"trips_completed"`
	TripsCancelled int       `json:"trips_cancelled"`
}
