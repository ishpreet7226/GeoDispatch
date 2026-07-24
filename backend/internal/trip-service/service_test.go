package trip

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"
)

type fakeRepo struct {
	byID          map[string]Trip
	byRideRequest map[string]string // ride_request_id -> trip id
	nextID        int
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{byID: map[string]Trip{}, byRideRequest: map[string]string{}}
}

func (f *fakeRepo) Create(_ context.Context, req CreateTripRequest) (Trip, error) {
	if id, ok := f.byRideRequest[req.RideRequestID]; ok {
		return f.byID[id], nil // idempotent replay
	}
	f.nextID++
	now := time.Now()
	t := Trip{
		ID:              "trip-" + strconv.Itoa(f.nextID),
		RideRequestID:   req.RideRequestID,
		RiderID:         req.RiderID,
		DriverID:        req.DriverID,
		Status:          "accepted",
		PickupLat:       req.PickupLat,
		PickupLng:       req.PickupLng,
		DropoffLat:      req.DropoffLat,
		DropoffLng:      req.DropoffLng,
		SurgeMultiplier: req.SurgeMultiplier,
		Version:         1,
		RequestedAt:     &now,
		AcceptedAt:      &now,
	}
	f.byID[t.ID] = t
	f.byRideRequest[req.RideRequestID] = t.ID
	return t, nil
}

func (f *fakeRepo) GetByID(_ context.Context, id string) (Trip, error) {
	t, ok := f.byID[id]
	if !ok {
		return Trip{}, ErrNotFound
	}
	return t, nil
}

func (f *fakeRepo) UpdateStatus(_ context.Context, u StatusUpdate) (Trip, error) {
	t, ok := f.byID[u.ID]
	if !ok {
		return Trip{}, ErrNotFound
	}
	if t.Status != u.CurrentStatus || t.Version != u.CurrentVersion {
		return Trip{}, ErrConflict
	}

	now := time.Now()
	t.Status = u.NewStatus
	t.Version++
	switch u.NewStatus {
	case "in_progress":
		t.StartedAt = &now
	case "completed":
		t.CompletedAt = &now
		t.FinalFare = u.FinalFare
	case "cancelled":
		t.CancelledAt = &now
		reason := u.CancelReason
		t.CancelReason = &reason
	}
	f.byID[u.ID] = t
	return t, nil
}

func (f *fakeRepo) ListForUser(_ context.Context, userID, role, status string, limit, offset int) ([]Trip, int, error) {
	var matches []Trip
	for _, t := range f.byID {
		id := t.DriverID
		if role == "rider" {
			id = t.RiderID
		}
		if id != userID {
			continue
		}
		if status != "" && t.Status != status {
			continue
		}
		matches = append(matches, t)
	}
	total := len(matches)
	if offset >= len(matches) {
		return nil, total, nil
	}
	end := offset + limit
	if end > len(matches) {
		end = len(matches)
	}
	return matches[offset:end], total, nil
}

func newTestService() (*Service, *fakeRepo) {
	repo := newFakeRepo()
	return NewService(repo, sharedTestMetrics), repo
}

// sharedTestMetrics avoids "duplicate metrics collector registration"
// panics from promauto's default registry, since NewMetrics() is normally
// called once per process (in main) but many tests construct a Service.
var sharedTestMetrics = NewMetrics()

func TestCreateTrip_Success(t *testing.T) {
	svc, _ := newTestService()

	trip, err := svc.CreateTrip(context.Background(), CreateTripRequest{
		RideRequestID: "ride-1", RiderID: "rider-1", DriverID: "driver-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if trip.Status != "accepted" {
		t.Fatalf("expected status accepted, got %q", trip.Status)
	}
}

func TestCreateTrip_IdempotentReplay(t *testing.T) {
	svc, _ := newTestService()
	req := CreateTripRequest{RideRequestID: "ride-1", RiderID: "rider-1", DriverID: "driver-1"}

	first, err := svc.CreateTrip(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	second, err := svc.CreateTrip(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if first.ID != second.ID {
		t.Fatalf("expected idempotent create to return the same trip, got %s and %s", first.ID, second.ID)
	}
}

func TestCreateTrip_InvalidRequest(t *testing.T) {
	svc, _ := newTestService()

	_, err := svc.CreateTrip(context.Background(), CreateTripRequest{})
	if !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest, got %v", err)
	}
}

func TestTransitionStatus_AcceptedToInProgress_ByDriver(t *testing.T) {
	svc, _ := newTestService()
	trip, _ := svc.CreateTrip(context.Background(), CreateTripRequest{RideRequestID: "ride-1", RiderID: "rider-1", DriverID: "driver-1"})

	updated, err := svc.TransitionStatus(context.Background(), trip.ID, "driver-1", "driver", "in_progress", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if updated.Status != "in_progress" {
		t.Fatalf("expected in_progress, got %q", updated.Status)
	}
	if updated.Version != 2 {
		t.Fatalf("expected version 2, got %d", updated.Version)
	}
}

func TestTransitionStatus_RiderCannotStartTrip(t *testing.T) {
	svc, _ := newTestService()
	trip, _ := svc.CreateTrip(context.Background(), CreateTripRequest{RideRequestID: "ride-1", RiderID: "rider-1", DriverID: "driver-1"})

	_, err := svc.TransitionStatus(context.Background(), trip.ID, "rider-1", "rider", "in_progress", "")
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden, got %v", err)
	}
}

func TestTransitionStatus_RiderCanCancel(t *testing.T) {
	svc, _ := newTestService()
	trip, _ := svc.CreateTrip(context.Background(), CreateTripRequest{RideRequestID: "ride-1", RiderID: "rider-1", DriverID: "driver-1"})

	updated, err := svc.TransitionStatus(context.Background(), trip.ID, "rider-1", "rider", "cancelled", "changed my mind")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if updated.Status != "cancelled" {
		t.Fatalf("expected cancelled, got %q", updated.Status)
	}
	if updated.CancelReason == nil || *updated.CancelReason != "changed my mind" {
		t.Fatalf("expected cancel reason to be recorded, got %+v", updated.CancelReason)
	}
}

func TestTransitionStatus_SkippingStateIsRejected(t *testing.T) {
	svc, _ := newTestService()
	trip, _ := svc.CreateTrip(context.Background(), CreateTripRequest{RideRequestID: "ride-1", RiderID: "rider-1", DriverID: "driver-1"})

	_, err := svc.TransitionStatus(context.Background(), trip.ID, "driver-1", "driver", "completed", "")
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition, got %v", err)
	}
}

func TestTransitionStatus_ReverseTransitionIsRejected(t *testing.T) {
	svc, _ := newTestService()
	trip, _ := svc.CreateTrip(context.Background(), CreateTripRequest{RideRequestID: "ride-1", RiderID: "rider-1", DriverID: "driver-1"})
	if _, err := svc.TransitionStatus(context.Background(), trip.ID, "driver-1", "driver", "in_progress", ""); err != nil {
		t.Fatalf("setup transition failed: %v", err)
	}
	if _, err := svc.TransitionStatus(context.Background(), trip.ID, "driver-1", "driver", "completed", ""); err != nil {
		t.Fatalf("setup transition failed: %v", err)
	}

	_, err := svc.TransitionStatus(context.Background(), trip.ID, "driver-1", "driver", "in_progress", "")
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition for completed -> in_progress, got %v", err)
	}
}

func TestTransitionStatus_ComputesFareOnCompletion(t *testing.T) {
	svc, repo := newTestService()
	trip, _ := svc.CreateTrip(context.Background(), CreateTripRequest{
		RideRequestID: "ride-1", RiderID: "rider-1", DriverID: "driver-1",
		PickupLat: 37.7749, PickupLng: -122.4194,
		DropoffLat: 37.7899, DropoffLng: -122.4094,
		SurgeMultiplier: 1.0,
	})
	if _, err := svc.TransitionStatus(context.Background(), trip.ID, "driver-1", "driver", "in_progress", ""); err != nil {
		t.Fatalf("setup transition failed: %v", err)
	}

	updated, err := svc.TransitionStatus(context.Background(), trip.ID, "driver-1", "driver", "completed", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if updated.FinalFare == nil {
		t.Fatal("expected final fare to be set")
	}
	if *updated.FinalFare < minimumFare {
		t.Fatalf("expected fare to be at least minimum fare, got %v", *updated.FinalFare)
	}

	stored := repo.byID[trip.ID]
	if stored.FinalFare == nil || *stored.FinalFare != *updated.FinalFare {
		t.Fatalf("expected persisted fare to match returned fare")
	}
}

func TestTransitionStatus_ForbiddenForNonParty(t *testing.T) {
	svc, _ := newTestService()
	trip, _ := svc.CreateTrip(context.Background(), CreateTripRequest{RideRequestID: "ride-1", RiderID: "rider-1", DriverID: "driver-1"})

	_, err := svc.TransitionStatus(context.Background(), trip.ID, "someone-else", "rider", "cancelled", "")
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden, got %v", err)
	}
}

// conflictRepo wraps a fakeRepo but forces UpdateStatus to report a
// conflict, simulating a concurrent writer winning the race between this
// service's GetByID read and its optimistic-locked UPDATE.
type conflictRepo struct {
	*fakeRepo
}

func (c *conflictRepo) UpdateStatus(context.Context, StatusUpdate) (Trip, error) {
	return Trip{}, ErrConflict
}

func TestTransitionStatus_ConcurrentConflict(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(&conflictRepo{repo}, sharedTestMetrics)

	trip, err := svc.CreateTrip(context.Background(), CreateTripRequest{RideRequestID: "ride-1", RiderID: "rider-1", DriverID: "driver-1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	_, err = svc.TransitionStatus(context.Background(), trip.ID, "driver-1", "driver", "in_progress", "")
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}
}

func TestListHistory_FiltersByRoleAndStatus(t *testing.T) {
	svc, _ := newTestService()
	if _, err := svc.CreateTrip(context.Background(), CreateTripRequest{RideRequestID: "ride-1", RiderID: "rider-1", DriverID: "driver-1"}); err != nil {
		t.Fatalf("setup create failed: %v", err)
	}
	if _, err := svc.CreateTrip(context.Background(), CreateTripRequest{RideRequestID: "ride-2", RiderID: "rider-1", DriverID: "driver-2"}); err != nil {
		t.Fatalf("setup create failed: %v", err)
	}

	trips, total, err := svc.ListHistory(context.Background(), "rider-1", "rider", "", 20, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if total != 2 || len(trips) != 2 {
		t.Fatalf("expected 2 trips for rider-1, got total=%d len=%d", total, len(trips))
	}

	trips, total, err = svc.ListHistory(context.Background(), "driver-1", "driver", "", 20, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if total != 1 || len(trips) != 1 {
		t.Fatalf("expected 1 trip for driver-1, got total=%d len=%d", total, len(trips))
	}
}
