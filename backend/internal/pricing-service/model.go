// Package pricing implements the Pricing Service: dynamic surge multiplier
// computation, Redis caching, PostgreSQL persistence, and Kafka event
// publishing, per docs/pricing-service.md.
package pricing

import "time"

// SurgeResult holds the outcome of a surge computation for one region.
type SurgeResult struct {
	RegionID     string
	Multiplier   float64
	DriverCount  int
	RequestCount int
	DemandRatio  float64
	ComputedAt   time.Time
	IsCached     bool
}

// RegionStats is the raw supply/demand snapshot used as surge input.
type RegionStats struct {
	RegionID     string
	DriverCount  int
	RequestCount int
}

// pricingHistoryRow maps to a row in pricing_history.
type pricingHistoryRow struct {
	RegionID     string
	Multiplier   float64
	DriverCount  int
	RequestCount int
}
