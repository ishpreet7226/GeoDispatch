package rider

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/yourorg/geodispatch/pkg/auth"
)

type fakeRepo struct {
	byEmail   map[string]Rider
	byID      map[string]Rider
	createErr error
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{byEmail: map[string]Rider{}, byID: map[string]Rider{}}
}

func (f *fakeRepo) Create(_ context.Context, rd Rider) (Rider, error) {
	if f.createErr != nil {
		return Rider{}, f.createErr
	}
	if _, exists := f.byEmail[rd.Email]; exists {
		return Rider{}, ErrDuplicateEmail
	}
	rd.ID = "rider-1"
	f.byEmail[rd.Email] = rd
	f.byID[rd.ID] = rd
	return rd, nil
}

func (f *fakeRepo) GetByEmail(_ context.Context, email string) (Rider, error) {
	rd, ok := f.byEmail[email]
	if !ok {
		return Rider{}, ErrNotFound
	}
	return rd, nil
}

func (f *fakeRepo) GetByID(_ context.Context, id string) (Rider, error) {
	rd, ok := f.byID[id]
	if !ok {
		return Rider{}, ErrNotFound
	}
	return rd, nil
}

type fakeTokenManager struct{}

func (fakeTokenManager) GenerateToken(userID, role string) (string, time.Time, error) {
	return "token-for-" + userID + "-" + role, time.Now().Add(time.Hour), nil
}

func (fakeTokenManager) ValidateToken(tokenString string) (*auth.Claims, error) {
	return &auth.Claims{UserID: "rider-1", Role: "rider"}, nil
}

func TestRegister_Success(t *testing.T) {
	svc := NewService(newFakeRepo(), fakeTokenManager{})

	rd, err := svc.Register(context.Background(), RegisterRequest{
		Name:     "Alice Rider",
		Email:    "alice@example.com",
		Password: "securepass123",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rd.Email != "alice@example.com" {
		t.Errorf("expected email to match, got %q", rd.Email)
	}
}

func TestRegister_DuplicateEmail(t *testing.T) {
	svc := NewService(newFakeRepo(), fakeTokenManager{})
	req := RegisterRequest{Name: "Alice", Email: "alice@example.com", Password: "securepass123"}

	if _, err := svc.Register(context.Background(), req); err != nil {
		t.Fatalf("unexpected error on first register: %v", err)
	}

	_, err := svc.Register(context.Background(), req)
	if !errors.Is(err, ErrDuplicateEmail) {
		t.Fatalf("expected ErrDuplicateEmail, got %v", err)
	}
}

func TestRegister_InvalidRequest(t *testing.T) {
	svc := NewService(newFakeRepo(), fakeTokenManager{})

	_, err := svc.Register(context.Background(), RegisterRequest{Name: "Alice", Email: "not-an-email", Password: "short"})
	if !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest, got %v", err)
	}
}

func TestLogin_Success(t *testing.T) {
	repo := newFakeRepo()
	hash, _ := bcrypt.GenerateFromPassword([]byte("securepass123"), bcrypt.DefaultCost)
	repo.byEmail["alice@example.com"] = Rider{ID: "rider-1", Email: "alice@example.com", PasswordHash: string(hash)}
	repo.byID["rider-1"] = repo.byEmail["alice@example.com"]

	svc := NewService(repo, fakeTokenManager{})

	token, _, err := svc.Login(context.Background(), "alice@example.com", "securepass123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token == "" {
		t.Error("expected non-empty token")
	}
}

func TestLogin_WrongPassword(t *testing.T) {
	repo := newFakeRepo()
	hash, _ := bcrypt.GenerateFromPassword([]byte("securepass123"), bcrypt.DefaultCost)
	repo.byEmail["alice@example.com"] = Rider{ID: "rider-1", Email: "alice@example.com", PasswordHash: string(hash)}

	svc := NewService(repo, fakeTokenManager{})

	_, _, err := svc.Login(context.Background(), "alice@example.com", "wrongpass")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}
}

func TestLogin_UnknownEmail(t *testing.T) {
	svc := NewService(newFakeRepo(), fakeTokenManager{})

	_, _, err := svc.Login(context.Background(), "nobody@example.com", "whatever1")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}
}

func TestGetProfile_NotFound(t *testing.T) {
	svc := NewService(newFakeRepo(), fakeTokenManager{})

	_, err := svc.GetProfile(context.Background(), "missing")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

type fakeRideRepo struct {
	byID   map[string]RideRequest
	nextID int
}

func newFakeRideRepo() *fakeRideRepo {
	return &fakeRideRepo{byID: map[string]RideRequest{}}
}

func (f *fakeRideRepo) Create(_ context.Context, rr RideRequest) (RideRequest, error) {
	f.nextID++
	rr.ID = "ride-" + strconv.Itoa(f.nextID)
	rr.Status = "pending"
	rr.RequestedAt = time.Now()
	f.byID[rr.ID] = rr
	return rr, nil
}

func (f *fakeRideRepo) GetByID(_ context.Context, id string) (RideRequest, error) {
	rr, ok := f.byID[id]
	if !ok {
		return RideRequest{}, ErrRideRequestNotFound
	}
	return rr, nil
}

func (f *fakeRideRepo) GetActivePendingForRider(_ context.Context, riderID string) (RideRequest, error) {
	for _, rr := range f.byID {
		if rr.RiderID == riderID && rr.Status == "pending" {
			return rr, nil
		}
	}
	return RideRequest{}, ErrRideRequestNotFound
}

func (f *fakeRideRepo) UpdateStatus(_ context.Context, id, status string, metadata map[string]any) (RideRequest, error) {
	rr, ok := f.byID[id]
	if !ok {
		return RideRequest{}, ErrRideRequestNotFound
	}
	rr.Status = status
	if metadata != nil {
		rr.Metadata = metadata
	}
	f.byID[id] = rr
	return rr, nil
}

func (f *fakeRideRepo) CancelIfCancellable(_ context.Context, id string) (RideRequest, error) {
	rr, ok := f.byID[id]
	if !ok {
		return RideRequest{}, ErrNotCancellable
	}
	if rr.Status != "pending" && rr.Status != "matched" {
		return RideRequest{}, ErrNotCancellable
	}
	rr.Status = "cancelled"
	f.byID[id] = rr
	return rr, nil
}

type fakeMatchingClient struct {
	response MatchResponse
	err      error
	calls    []MatchRequest
}

func (f *fakeMatchingClient) Match(_ context.Context, req MatchRequest) (MatchResponse, error) {
	f.calls = append(f.calls, req)
	if f.err != nil {
		return MatchResponse{}, f.err
	}
	return f.response, nil
}

func validRideRequest() SubmitRideRequest {
	return SubmitRideRequest{PickupLat: 37.7749, PickupLng: -122.4194, DropoffLat: 37.7899, DropoffLng: -122.4094}
}

func TestSubmitRideRequest_Matched(t *testing.T) {
	rides := newFakeRideRepo()
	matching := &fakeMatchingClient{response: MatchResponse{Matched: true, DriverID: "driver-1", TripID: "trip-1", TripStatus: "accepted", ETASeconds: 240}}
	svc := NewService(newFakeRepo(), fakeTokenManager{}).WithRides(rides, matching)

	rr, match, err := svc.SubmitRideRequest(context.Background(), "rider-1", validRideRequest())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rr.Status != "matched" {
		t.Fatalf("expected status matched, got %q", rr.Status)
	}
	if !match.Matched || match.DriverID != "driver-1" {
		t.Fatalf("unexpected match result: %+v", match)
	}
	if len(matching.calls) != 1 || matching.calls[0].RideRequestID != rr.ID {
		t.Fatalf("expected matching to be called with the new ride request ID, got %+v", matching.calls)
	}
}

func TestSubmitRideRequest_Unmatched(t *testing.T) {
	rides := newFakeRideRepo()
	matching := &fakeMatchingClient{response: MatchResponse{Matched: false}}
	svc := NewService(newFakeRepo(), fakeTokenManager{}).WithRides(rides, matching)

	rr, match, err := svc.SubmitRideRequest(context.Background(), "rider-1", validRideRequest())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rr.Status != "unmatched" {
		t.Fatalf("expected status unmatched, got %q", rr.Status)
	}
	if match.Matched {
		t.Fatal("expected match.Matched to be false")
	}
}

func TestSubmitRideRequest_RejectsDuplicateActiveRequest(t *testing.T) {
	rides := newFakeRideRepo()
	// The first submit's match fails, so the ride request remains "pending".
	matching := &fakeMatchingClient{err: ErrMatchingServiceUnavailable}
	svc := NewService(newFakeRepo(), fakeTokenManager{}).WithRides(rides, matching)

	if _, _, err := svc.SubmitRideRequest(context.Background(), "rider-1", validRideRequest()); !errors.Is(err, ErrMatchingServiceUnavailable) {
		t.Fatalf("expected ErrMatchingServiceUnavailable on first submit, got %v", err)
	}

	_, _, err := svc.SubmitRideRequest(context.Background(), "rider-1", validRideRequest())
	if !errors.Is(err, ErrActiveRequestExists) {
		t.Fatalf("expected ErrActiveRequestExists, got %v", err)
	}
}

func TestSubmitRideRequest_InvalidCoordinates(t *testing.T) {
	rides := newFakeRideRepo()
	matching := &fakeMatchingClient{}
	svc := NewService(newFakeRepo(), fakeTokenManager{}).WithRides(rides, matching)

	_, _, err := svc.SubmitRideRequest(context.Background(), "rider-1", SubmitRideRequest{PickupLat: 999})
	if !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest, got %v", err)
	}
}

func TestSubmitRideRequest_MatchingUnavailableKeepsRequestPending(t *testing.T) {
	rides := newFakeRideRepo()
	matching := &fakeMatchingClient{err: ErrMatchingServiceUnavailable}
	svc := NewService(newFakeRepo(), fakeTokenManager{}).WithRides(rides, matching)

	rr, _, err := svc.SubmitRideRequest(context.Background(), "rider-1", validRideRequest())
	if !errors.Is(err, ErrMatchingServiceUnavailable) {
		t.Fatalf("expected ErrMatchingServiceUnavailable, got %v", err)
	}
	if rr.Status != "pending" {
		t.Fatalf("expected ride request to remain pending, got %q", rr.Status)
	}
}

func TestCancelRideRequest_Success(t *testing.T) {
	rides := newFakeRideRepo()
	svc := NewService(newFakeRepo(), fakeTokenManager{}).WithRides(rides, &fakeMatchingClient{})

	created, err := rides.Create(context.Background(), RideRequest{RiderID: "rider-1"})
	if err != nil {
		t.Fatal(err)
	}

	rr, err := svc.CancelRideRequest(context.Background(), "rider-1", created.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rr.Status != "cancelled" {
		t.Fatalf("expected cancelled, got %q", rr.Status)
	}
}

func TestCancelRideRequest_WrongRider(t *testing.T) {
	rides := newFakeRideRepo()
	svc := NewService(newFakeRepo(), fakeTokenManager{}).WithRides(rides, &fakeMatchingClient{})

	created, err := rides.Create(context.Background(), RideRequest{RiderID: "rider-1"})
	if err != nil {
		t.Fatal(err)
	}

	_, err = svc.CancelRideRequest(context.Background(), "rider-2", created.ID)
	if !errors.Is(err, ErrNotRideOwner) {
		t.Fatalf("expected ErrNotRideOwner, got %v", err)
	}
}
