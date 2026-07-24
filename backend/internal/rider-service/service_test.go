package rider

import (
	"context"
	"errors"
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
