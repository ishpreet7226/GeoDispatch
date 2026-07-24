package rider

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newTestHandler() (*Handler, *fakeRepo) {
	repo := newFakeRepo()
	svc := NewService(repo, fakeTokenManager{})
	return NewHandler(svc), repo
}

func doRequest(t *testing.T, mux *http.ServeMux, method, path string, body any, bearer string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestHandleRegister_Created(t *testing.T) {
	h, _ := newTestHandler()
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doRequest(t, mux, http.MethodPost, "/riders/register", RegisterRequest{
		Name: "Alice Rider", Email: "alice@example.com", Password: "securepass123",
	}, "")

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleRegister_DuplicateEmail(t *testing.T) {
	h, _ := newTestHandler()
	mux := http.NewServeMux()
	h.Register(mux)

	req := RegisterRequest{Name: "Alice Rider", Email: "alice@example.com", Password: "securepass123"}
	doRequest(t, mux, http.MethodPost, "/riders/register", req, "")
	rec := doRequest(t, mux, http.MethodPost, "/riders/register", req, "")

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleLogin_WrongPassword(t *testing.T) {
	h, _ := newTestHandler()
	mux := http.NewServeMux()
	h.Register(mux)

	doRequest(t, mux, http.MethodPost, "/riders/register", RegisterRequest{
		Name: "Alice Rider", Email: "alice@example.com", Password: "securepass123",
	}, "")

	rec := doRequest(t, mux, http.MethodPost, "/riders/login", LoginRequest{
		Email: "alice@example.com", Password: "wrongpass",
	}, "")

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleMe_RequiresAuth(t *testing.T) {
	h, _ := newTestHandler()
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doRequest(t, mux, http.MethodGet, "/riders/me", nil, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleMe_WithAuth(t *testing.T) {
	h, repo := newTestHandler()
	repo.byID["rider-1"] = Rider{ID: "rider-1", Email: "alice@example.com"}
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doRequest(t, mux, http.MethodGet, "/riders/me", nil, "any-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func newTestHandlerWithRides(matching MatchingClient) (*Handler, *fakeRideRepo) {
	rides := newFakeRideRepo()
	svc := NewService(newFakeRepo(), fakeTokenManager{}).WithRides(rides, matching)
	return NewHandler(svc), rides
}

func TestHandleSubmitRide_Matched(t *testing.T) {
	h, _ := newTestHandlerWithRides(&fakeMatchingClient{response: MatchResponse{Matched: true, DriverID: "driver-1", TripID: "trip-1", TripStatus: "accepted"}})
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doRequest(t, mux, http.MethodPost, "/rides", SubmitRideRequest{
		PickupLat: 37.7749, PickupLng: -122.4194, DropoffLat: 37.7899, DropoffLng: -122.4094,
	}, "any-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var body struct {
		Status   string `json:"status"`
		DriverID string `json:"driver_id"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Status != "matched" || body.DriverID != "driver-1" {
		t.Fatalf("unexpected response: %+v", body)
	}
}

func TestHandleSubmitRide_InvalidCoordinates(t *testing.T) {
	h, _ := newTestHandlerWithRides(&fakeMatchingClient{})
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doRequest(t, mux, http.MethodPost, "/rides", SubmitRideRequest{PickupLat: 999}, "any-token")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleSubmitRide_RequiresAuth(t *testing.T) {
	h, _ := newTestHandlerWithRides(&fakeMatchingClient{})
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doRequest(t, mux, http.MethodPost, "/rides", SubmitRideRequest{}, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleCancelRide_Success(t *testing.T) {
	h, rides := newTestHandlerWithRides(&fakeMatchingClient{})
	mux := http.NewServeMux()
	h.Register(mux)

	created, err := rides.Create(context.Background(), RideRequest{RiderID: "rider-1"})
	if err != nil {
		t.Fatal(err)
	}

	rec := doRequest(t, mux, http.MethodDelete, "/rides/"+created.ID, nil, "any-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleGetRide_NotFound(t *testing.T) {
	h, _ := newTestHandlerWithRides(&fakeMatchingClient{})
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doRequest(t, mux, http.MethodGet, "/rides/missing", nil, "any-token")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}
