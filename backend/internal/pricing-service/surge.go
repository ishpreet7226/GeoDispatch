package pricing

import "math"

// peakHours lists the hour ranges (UTC, 24-hour clock) during which a 1.15×
// multiplier boost is applied, per docs/pricing-service.md.
// Ranges are [start, end) — open on the right end.
var peakHours = [][2]int{
	{7, 9},   // 7–9 AM
	{17, 20}, // 5–8 PM
	{22, 26}, // 10 PM–2 AM (26 = next-day 2 AM; handled with modular hour)
}

// ComputeSurge implements the piecewise-linear surge multiplier formula from
// docs/pricing-service.md, including peak-hour adjustment.
//
//	demand_rate  = requestCount / 5   (requests per minute over 5-min window)
//	supply_rate  = driverCount
//	demand_ratio = demand_rate / max(supply_rate, 1)
func ComputeSurge(driverCount, requestCount, hourUTC int) float64 {
	supplyRate := math.Max(float64(driverCount), 1)
	demandRate := float64(requestCount) / 5.0
	ratio := demandRate / supplyRate

	var m float64
	switch {
	case ratio < 0.5:
		m = 1.0
	case ratio < 1.0:
		m = 1.0 + (ratio-0.5)*0.8
	case ratio < 2.0:
		m = 1.4 + (ratio-1.0)*0.6
	default:
		m = math.Min(2.0+(ratio-2.0)*0.3, 3.5)
	}

	if isPeakHour(hourUTC) {
		m = math.Min(m*1.15, 3.5)
	}
	return m
}

// DemandRatio returns demand_rate / max(supply_rate, 1) for diagnostics.
func DemandRatio(driverCount, requestCount int) float64 {
	supply := math.Max(float64(driverCount), 1)
	demand := float64(requestCount) / 5.0
	return demand / supply
}

func isPeakHour(hourUTC int) bool {
	// Normalise hour to [0,24)
	h := hourUTC % 24
	for _, r := range peakHours {
		start, end := r[0], r[1]
		if end > 24 {
			// Wraps midnight: e.g. [22,26) → hourUTC >= 22 OR hour < 2
			if h >= start || h < end-24 {
				return true
			}
		} else {
			if h >= start && h < end {
				return true
			}
		}
	}
	return false
}
