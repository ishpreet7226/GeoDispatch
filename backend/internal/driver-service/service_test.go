package driver

import (
	"context"
	"errors"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/yourorg/geodispatch/pkg/auth"
)

type fakeRepo struct {
	byEmail   map[string]Driver
	byID      map[string]Driver
	createErr error
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{byEmail: map[string]Driver{}, byID: map[string]Driver{}}
}

func (f *fakeRepo) Create(_ context.Context, d Driver) (Driver, error) {
	if f.createErr != nil {
		return Driver{}, f.createErr
	}
	if _, exists := f.byEmail[d.Email]; exists {
		return Driver{}, ErrDuplicateEmail
	}
	d.ID = "driver-1"
	f.byEmail[d.Email] = d
	f.byID[d.ID] = d
	return d, nil
}

func (f *fakeRepo) GetByEmail(_ context.Context, email string) (Driver, error) {
	d, ok := f.byEmail[email]
	if !ok {
		return Driver{}, ErrNotFound
	}
	return d, nil
}

func (f *fakeRepo) GetByID(_ context.Context, id string) (Driver, error) {
	d, ok := f.byID[id]
	if !ok {
		return Driver{}, ErrNotFound
	}
	return d, nil
}

func (f *fakeRepo) UpdateStatus(_ context.Context, id, status string) error {
	d, ok := f.byID[id]
	if !ok {
		return ErrNotFound
	}
	d.Status = status
	f.byID[id] = d
	f.byEmail[d.Email] = d
	return nil
}

type fakeGeoRepo struct {
	locations map[string]LocationUpdate
	statuses  map[string]string
	nearby    []NearbyDriver
	nearbyErr error
}

func newFakeGeoRepo() *fakeGeoRepo {
	return &fakeGeoRepo{locations: map[string]LocationUpdate{}, statuses: map[string]string{}}
}

func (f *fakeGeoRepo) UpdateLocation(_ context.Context, u LocationUpdate) error {
	f.locations[u.DriverID] = u
	f.statuses[u.DriverID] = "online"
	return nil
}

func (f *fakeGeoRepo) SetStatus(_ context.Context, driverID, status string) error {
	f.statuses[driverID] = status
	return nil
}

func (f *fakeGeoRepo) RemoveDriver(_ context.Context, driverID string) error {
	delete(f.locations, driverID)
	delete(f.statuses, driverID)
	return nil
}

func (f *fakeGeoRepo) Nearby(_ context.Context, _, _, _ float64, _ int) ([]NearbyDriver, error) {
	if f.nearbyErr != nil {
		return nil, f.nearbyErr
	}
	return f.nearby, nil
}

type fakeTokenManager struct{}

func (fakeTokenManager) GenerateToken(userID, role string) (string, time.Time, error) {
	return "token-for-" + userID + "-" + role, time.Now().Add(time.Hour), nil
}

func (fakeTokenManager) ValidateToken(tokenString string) (*auth.Claims, error) {
	return &auth.Claims{UserID: "driver-1", Role: "driver"}, nil
}

func TestRegister_Success(t *testing.T) {
	svc := NewService(newFakeRepo(), fakeTokenManager{})

	d, err := svc.Register(context.Background(), RegisterRequest{
		Name:     "John Driver",
		Email:    "john@example.com",
		Password: "securepass123",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.Email != "john@example.com" {
		t.Errorf("expected email to match, got %q", d.Email)
	}
	if d.VehicleType != "standard" {
		t.Errorf("expected default vehicle_type standard, got %q", d.VehicleType)
	}
}

func TestRegister_DuplicateEmail(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo, fakeTokenManager{})
	req := RegisterRequest{Name: "John", Email: "john@example.com", Password: "securepass123"}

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

	_, err := svc.Register(context.Background(), RegisterRequest{Name: "John", Email: "not-an-email", Password: "short"})
	if !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest, got %v", err)
	}
}

func TestLogin_Success(t *testing.T) {
	repo := newFakeRepo()
	hash, _ := bcrypt.GenerateFromPassword([]byte("securepass123"), bcrypt.DefaultCost)
	repo.byEmail["john@example.com"] = Driver{ID: "driver-1", Email: "john@example.com", PasswordHash: string(hash)}
	repo.byID["driver-1"] = repo.byEmail["john@example.com"]

	svc := NewService(repo, fakeTokenManager{})

	token, _, err := svc.Login(context.Background(), "john@example.com", "securepass123")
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
	repo.byEmail["john@example.com"] = Driver{ID: "driver-1", Email: "john@example.com", PasswordHash: string(hash)}

	svc := NewService(repo, fakeTokenManager{})

	_, _, err := svc.Login(context.Background(), "john@example.com", "wrongpass")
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

func TestToggleAvailability_Success(t *testing.T) {
	repo := newFakeRepo()
	repo.byID["driver-1"] = Driver{ID: "driver-1", Email: "john@example.com", Status: "offline"}
	repo.byEmail["john@example.com"] = repo.byID["driver-1"]

	svc := NewService(repo, fakeTokenManager{})

	if err := svc.ToggleAvailability(context.Background(), "driver-1", "online"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if repo.byID["driver-1"].Status != "online" {
		t.Errorf("expected status online, got %q", repo.byID["driver-1"].Status)
	}
}

func TestToggleAvailability_InvalidStatus(t *testing.T) {
	repo := newFakeRepo()
	repo.byID["driver-1"] = Driver{ID: "driver-1"}

	svc := NewService(repo, fakeTokenManager{})

	err := svc.ToggleAvailability(context.Background(), "driver-1", "not-a-status")
	if !errors.Is(err, ErrInvalidStatus) {
		t.Fatalf("expected ErrInvalidStatus, got %v", err)
	}
}

func TestGetProfile_NotFound(t *testing.T) {
	svc := NewService(newFakeRepo(), fakeTokenManager{})

	_, err := svc.GetProfile(context.Background(), "missing")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestRecordLocation_Success(t *testing.T) {
	geo := newFakeGeoRepo()
	svc := NewService(newFakeRepo(), fakeTokenManager{}).WithGeo(geo)

	err := svc.RecordLocation(context.Background(), LocationUpdate{DriverID: "driver-1", Lat: 37.77, Lng: -122.41})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := geo.locations["driver-1"]; !ok {
		t.Fatal("expected location to be recorded")
	}
}

func TestRecordLocation_InvalidCoordinates(t *testing.T) {
	svc := NewService(newFakeRepo(), fakeTokenManager{}).WithGeo(newFakeGeoRepo())

	err := svc.RecordLocation(context.Background(), LocationUpdate{DriverID: "driver-1", Lat: 999, Lng: 0})
	if !errors.Is(err, ErrInvalidLocation) {
		t.Fatalf("expected ErrInvalidLocation, got %v", err)
	}
}

func TestRecordLocation_NoGeoRepository(t *testing.T) {
	svc := NewService(newFakeRepo(), fakeTokenManager{})

	err := svc.RecordLocation(context.Background(), LocationUpdate{DriverID: "driver-1", Lat: 1, Lng: 1})
	if !errors.Is(err, ErrGeoUnavailable) {
		t.Fatalf("expected ErrGeoUnavailable, got %v", err)
	}
}

func TestToggleAvailability_OfflineRemovesFromGeo(t *testing.T) {
	repo := newFakeRepo()
	repo.byID["driver-1"] = Driver{ID: "driver-1", Email: "john@example.com", Status: "online"}
	geo := newFakeGeoRepo()
	geo.locations["driver-1"] = LocationUpdate{DriverID: "driver-1"}
	geo.statuses["driver-1"] = "online"

	svc := NewService(repo, fakeTokenManager{}).WithGeo(geo)

	if err := svc.ToggleAvailability(context.Background(), "driver-1", "offline"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := geo.locations["driver-1"]; ok {
		t.Error("expected driver to be removed from geo index")
	}
}

func TestMarkDisconnected_SetsOfflineStatusOnly(t *testing.T) {
	repo := newFakeRepo()
	repo.byID["driver-1"] = Driver{ID: "driver-1", Status: "online"}
	geo := newFakeGeoRepo()
	geo.locations["driver-1"] = LocationUpdate{DriverID: "driver-1"}
	geo.statuses["driver-1"] = "online"

	svc := NewService(repo, fakeTokenManager{}).WithGeo(geo)

	if err := svc.MarkDisconnected(context.Background(), "driver-1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if geo.statuses["driver-1"] != "offline" {
		t.Errorf("expected geo status offline, got %q", geo.statuses["driver-1"])
	}
	if _, ok := geo.locations["driver-1"]; !ok {
		t.Error("expected driver to remain in geo index for reconnect")
	}
	if repo.byID["driver-1"].Status != "online" {
		t.Error("expected persisted Postgres status to be untouched")
	}
}

func TestNearbyDrivers_ReturnsFromGeo(t *testing.T) {
	geo := newFakeGeoRepo()
	geo.nearby = []NearbyDriver{{DriverID: "driver-1", DistanceKM: 0.5, Status: "online"}}
	svc := NewService(newFakeRepo(), fakeTokenManager{}).WithGeo(geo)

	results, err := svc.NearbyDrivers(context.Background(), 37.77, -122.41, 2, 10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) != 1 || results[0].DriverID != "driver-1" {
		t.Fatalf("unexpected results: %+v", results)
	}
}

func TestNearbyDrivers_NoGeoRepository(t *testing.T) {
	svc := NewService(newFakeRepo(), fakeTokenManager{})

	_, err := svc.NearbyDrivers(context.Background(), 0, 0, 1, 10)
	if !errors.Is(err, ErrGeoUnavailable) {
		t.Fatalf("expected ErrGeoUnavailable, got %v", err)
	}
}
