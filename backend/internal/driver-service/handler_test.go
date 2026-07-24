package driver

import (
	"bytes"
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

	rec := doRequest(t, mux, http.MethodPost, "/drivers/register", RegisterRequest{
		Name: "John Driver", Email: "john@example.com", Password: "securepass123",
	}, "")

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleRegister_DuplicateEmail(t *testing.T) {
	h, _ := newTestHandler()
	mux := http.NewServeMux()
	h.Register(mux)

	req := RegisterRequest{Name: "John Driver", Email: "john@example.com", Password: "securepass123"}
	doRequest(t, mux, http.MethodPost, "/drivers/register", req, "")
	rec := doRequest(t, mux, http.MethodPost, "/drivers/register", req, "")

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleLogin_WrongPassword(t *testing.T) {
	h, _ := newTestHandler()
	mux := http.NewServeMux()
	h.Register(mux)

	doRequest(t, mux, http.MethodPost, "/drivers/register", RegisterRequest{
		Name: "John Driver", Email: "john@example.com", Password: "securepass123",
	}, "")

	rec := doRequest(t, mux, http.MethodPost, "/drivers/login", LoginRequest{
		Email: "john@example.com", Password: "wrongpass",
	}, "")

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleAvailability_RequiresAuth(t *testing.T) {
	h, _ := newTestHandler()
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doRequest(t, mux, http.MethodPatch, "/drivers/availability", AvailabilityRequest{Status: "online"}, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleAvailability_WithAuth(t *testing.T) {
	h, repo := newTestHandler()
	repo.byID["driver-1"] = Driver{ID: "driver-1", Email: "john@example.com", Status: "offline"}
	mux := http.NewServeMux()
	h.Register(mux)

	rec := doRequest(t, mux, http.MethodPatch, "/drivers/availability", AvailabilityRequest{Status: "online"}, "any-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}
