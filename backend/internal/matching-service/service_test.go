package matching

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

type fakeGeo struct {
	candidates map[string][]Candidate // keyed by radius bucket (stringified) for expanding-radius tests
	defaultSet []Candidate
	locked     map[string]bool
	reserved   map[string]string
	reserveErr error
	findErr    error
}

func newFakeGeo() *fakeGeo {
	return &fakeGeo{locked: map[string]bool{}, reserved: map[string]string{}}
}

func (f *fakeGeo) FindCandidates(_ context.Context, _, _, radiusKm float64, _ int) ([]Candidate, error) {
	if f.findErr != nil {
		return nil, f.findErr
	}
	if set, ok := f.candidates[radiusBucket(radiusKm)]; ok {
		return set, nil
	}
	return f.defaultSet, nil
}

func (f *fakeGeo) TryReserve(_ context.Context, driverID, _ string, _ time.Duration) (bool, error) {
	if f.reserveErr != nil {
		return false, f.reserveErr
	}
	if f.locked[driverID] {
		return false, nil
	}
	f.locked[driverID] = true
	return true, nil
}

func (f *fakeGeo) MarkReserved(_ context.Context, driverID, tripID string) error {
	f.reserved[driverID] = tripID
	return nil
}

func (f *fakeGeo) ReleaseReservation(_ context.Context, driverID, _ string) error {
	delete(f.locked, driverID)
	delete(f.reserved, driverID)
	return nil
}

func radiusBucket(radiusKm float64) string {
	// Buckets radii into coarse steps so tests can assert behavior at a
	// specific expansion without depending on exact float multiplication.
	switch {
	case radiusKm < 3:
		return "1"
	case radiusKm < 4:
		return "2"
	default:
		return "3"
	}
}

type fakeTripClient struct {
	createErr error
	created   []CreateTripRequest
}

func (f *fakeTripClient) CreateTrip(_ context.Context, req CreateTripRequest) (Trip, error) {
	f.created = append(f.created, req)
	if f.createErr != nil {
		return Trip{}, f.createErr
	}
	return Trip{ID: "trip-1", Status: "accepted"}, nil
}

func testConfig() Config {
	cfg := DefaultConfig()
	cfg.RetryDelay = time.Millisecond
	return cfg
}

// sharedTestMetrics avoids "duplicate metrics collector registration"
// panics from promauto's default registry, since NewMetrics() is normally
// called once per process (in main) but many tests construct a Service.
var sharedTestMetrics = NewMetrics()

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func validRequest() RideRequest {
	return RideRequest{
		RideRequestID: "ride-1",
		RiderID:       "rider-1",
		PickupLat:     37.7749,
		PickupLng:     -122.4194,
		DropoffLat:    37.7899,
		DropoffLng:    -122.4094,
	}
}

func TestFindAndReserveDriver_MatchesNearestOnFirstAttempt(t *testing.T) {
	geo := newFakeGeo()
	geo.defaultSet = []Candidate{{DriverID: "driver-1", DistanceKM: 0.8}}
	trips := &fakeTripClient{}
	svc := NewService(geo, trips, testConfig(), sharedTestMetrics, testLogger())

	result, err := svc.FindAndReserveDriver(context.Background(), validRequest())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.DriverID != "driver-1" {
		t.Fatalf("expected driver-1, got %s", result.DriverID)
	}
	if result.Trip.ID != "trip-1" {
		t.Fatalf("expected trip-1, got %s", result.Trip.ID)
	}
	if len(trips.created) != 1 || trips.created[0].DriverID != "driver-1" {
		t.Fatalf("expected trip creation for driver-1, got %+v", trips.created)
	}
}

func TestFindAndReserveDriver_SkipsLockedDriver(t *testing.T) {
	geo := newFakeGeo()
	geo.locked["driver-1"] = true // already reserved by a concurrent matcher
	geo.defaultSet = []Candidate{{DriverID: "driver-1", DistanceKM: 0.5}, {DriverID: "driver-2", DistanceKM: 0.9}}
	trips := &fakeTripClient{}
	svc := NewService(geo, trips, testConfig(), sharedTestMetrics, testLogger())

	result, err := svc.FindAndReserveDriver(context.Background(), validRequest())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.DriverID != "driver-2" {
		t.Fatalf("expected driver-2 (driver-1 was locked), got %s", result.DriverID)
	}
}

func TestFindAndReserveDriver_ExpandsRadiusWhenNoCandidates(t *testing.T) {
	geo := newFakeGeo()
	geo.candidates = map[string][]Candidate{
		"1": {},                                        // initial 2km radius: nothing
		"2": {{DriverID: "driver-1", DistanceKM: 2.5}}, // expanded radius: found
	}
	trips := &fakeTripClient{}
	svc := NewService(geo, trips, testConfig(), sharedTestMetrics, testLogger())

	result, err := svc.FindAndReserveDriver(context.Background(), validRequest())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.DriverID != "driver-1" {
		t.Fatalf("expected driver-1 after radius expansion, got %s", result.DriverID)
	}
}

func TestFindAndReserveDriver_NoDriverAfterRetries(t *testing.T) {
	geo := newFakeGeo()
	trips := &fakeTripClient{}
	svc := NewService(geo, trips, testConfig(), sharedTestMetrics, testLogger())

	_, err := svc.FindAndReserveDriver(context.Background(), validRequest())
	if !errors.Is(err, ErrNoDriverAvailable) {
		t.Fatalf("expected ErrNoDriverAvailable, got %v", err)
	}
}

func TestFindAndReserveDriver_ReleasesLockWhenTripCreationFails(t *testing.T) {
	geo := newFakeGeo()
	geo.defaultSet = []Candidate{{DriverID: "driver-1", DistanceKM: 0.5}}
	trips := &fakeTripClient{createErr: errors.New("trip service down")}
	svc := NewService(geo, trips, testConfig(), sharedTestMetrics, testLogger())

	_, err := svc.FindAndReserveDriver(context.Background(), validRequest())
	if err == nil {
		t.Fatal("expected an error when trip creation fails")
	}
	if geo.locked["driver-1"] {
		t.Fatal("expected lock to be released after trip creation failure")
	}
}

func TestFindAndReserveDriver_InvalidRequest(t *testing.T) {
	svc := NewService(newFakeGeo(), &fakeTripClient{}, testConfig(), sharedTestMetrics, testLogger())

	_, err := svc.FindAndReserveDriver(context.Background(), RideRequest{})
	if !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest, got %v", err)
	}
}

func TestEstimateETASeconds(t *testing.T) {
	// 25km/h with 20% buffer -> 1km takes (1/25)*3600*1.2 = 172.8s
	got := EstimateETASeconds(1.0)
	if got != 172 {
		t.Fatalf("expected 172 seconds, got %d", got)
	}
}
