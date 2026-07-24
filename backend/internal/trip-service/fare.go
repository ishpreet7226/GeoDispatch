package trip

import "math"

const (
	baseFlagFall  = 2.50
	perKMRate     = 1.25
	perMinRate    = 0.20
	minimumFare   = 5.00
	maximumFare   = 500.00
	earthRadiusKM = 6371.0
)

// HaversineKM returns the great-circle distance in kilometers between two
// lat/lng points.
func HaversineKM(lat1, lng1, lat2, lng2 float64) float64 {
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLng := (lng2 - lng1) * rad

	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
	return earthRadiusKM * c
}

// ComputeFare implements the fare formula from docs/trip-service.md,
// clamped to the documented $5.00 minimum and $500.00 maximum.
func ComputeFare(distanceKM, durationMin, surgeMultiplier float64) float64 {
	raw := baseFlagFall + perKMRate*distanceKM + perMinRate*durationMin
	fare := raw * surgeMultiplier

	switch {
	case fare < minimumFare:
		fare = minimumFare
	case fare > maximumFare:
		fare = maximumFare
	}
	return math.Round(fare*100) / 100
}
