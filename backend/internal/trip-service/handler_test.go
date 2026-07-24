package trip

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yourorg/geodispatch/pkg/auth"
)

// fakeTokenValidator decodes bearer tokens of the form "userID:role" so
// tests can act as an arbitrary rider or driver without a real JWT.
type fakeTokenValidator struct{}

func (fakeTokenValidator) ValidateToken(tokenString string) (*auth.Claims, error) {
	parts := strings.SplitN(tokenString, ":", 2)
	if len(parts) != 2 {
		return nil, auth.ErrInvalidToken
	}
	return &auth.Claims{UserID: parts[0], Role: parts[1]}, nil
}

func newTestHandler() (*Handler, *fakeRepo) {
	repo := newFakeRepo()
	svc := NewService(repo, sharedTestMetrics)
	return NewHandler(svc, fakeTokenValidator{}), repo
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

func TestHandleInternalCreate_Success(t *testing.T) {
	h, _ := newTestHandler()
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doRequest(t, mux, http.MethodPost, "/internal/trips", createTripWireRequest{
		RideRequestID: "ride-1", RiderID: "rider-1", DriverID: "driver-1",
	}, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleGet_RequiresAuth(t *testing.T) {
	h, _ := newTestHandler()
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doRequest(t, mux, http.MethodGet, "/trips/trip-1", nil, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleGet_NotAPartyToTrip(t *testing.T) {
	h, repo := newTestHandler()
	repo.byID["trip-1"] = Trip{ID: "trip-1", RiderID: "rider-1", DriverID: "driver-1", Status: "accepted"}
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doRequest(t, mux, http.MethodGet, "/trips/trip-1", nil, "someone-else:rider")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleGet_Success(t *testing.T) {
	h, repo := newTestHandler()
	repo.byID["trip-1"] = Trip{ID: "trip-1", RiderID: "rider-1", DriverID: "driver-1", Status: "accepted", Version: 1}
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doRequest(t, mux, http.MethodGet, "/trips/trip-1", nil, "rider-1:rider")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleUpdateStatus_ForbiddenForRider(t *testing.T) {
	h, repo := newTestHandler()
	repo.byID["trip-1"] = Trip{ID: "trip-1", RiderID: "rider-1", DriverID: "driver-1", Status: "accepted", Version: 1}
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doRequest(t, mux, http.MethodPatch, "/trips/trip-1/status", StatusUpdateRequest{Status: "in_progress"}, "rider-1:rider")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleUpdateStatus_Success(t *testing.T) {
	h, repo := newTestHandler()
	repo.byID["trip-1"] = Trip{ID: "trip-1", RiderID: "rider-1", DriverID: "driver-1", Status: "accepted", Version: 1}
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doRequest(t, mux, http.MethodPatch, "/trips/trip-1/status", StatusUpdateRequest{Status: "in_progress"}, "driver-1:driver")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var body struct {
		Version int `json:"version"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Version != 2 {
		t.Fatalf("expected version 2, got %d", body.Version)
	}
}

func TestHandleUpdateStatus_InvalidTransition(t *testing.T) {
	h, repo := newTestHandler()
	repo.byID["trip-1"] = Trip{ID: "trip-1", RiderID: "rider-1", DriverID: "driver-1", Status: "accepted", Version: 1}
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doRequest(t, mux, http.MethodPatch, "/trips/trip-1/status", StatusUpdateRequest{Status: "completed"}, "driver-1:driver")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleHistory_ScopedToCurrentUser(t *testing.T) {
	h, repo := newTestHandler()
	repo.byID["trip-1"] = Trip{ID: "trip-1", RiderID: "rider-1", DriverID: "driver-1", Status: "completed"}
	repo.byID["trip-2"] = Trip{ID: "trip-2", RiderID: "rider-2", DriverID: "driver-2", Status: "completed"}
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doRequest(t, mux, http.MethodGet, "/trips/history", nil, "rider-1:rider")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var body struct {
		Total int `json:"total"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Total != 1 {
		t.Fatalf("expected 1 trip for rider-1, got %d", body.Total)
	}
}
