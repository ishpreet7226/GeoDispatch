package rider

import (
	"context"
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/yourorg/geodispatch/pkg/auth"
)

// ErrInvalidRequest is returned when a request fails validation.
var ErrInvalidRequest = errors.New("invalid request")

// ErrInvalidCredentials is returned on login failure.
var ErrInvalidCredentials = errors.New("invalid credentials")

// TokenManager generates and validates JWTs.
type TokenManager interface {
	GenerateToken(userID, role string) (string, time.Time, error)
	ValidateToken(tokenString string) (*auth.Claims, error)
}

// Service implements the Rider Service business logic.
type Service struct {
	repo Repository
	auth TokenManager
}

// NewService constructs a Service.
func NewService(repo Repository, tokenManager TokenManager) *Service {
	return &Service{repo: repo, auth: tokenManager}
}

// Register hashes the password and creates a new rider account.
func (s *Service) Register(ctx context.Context, req RegisterRequest) (Rider, error) {
	if strings.TrimSpace(req.Name) == "" || !strings.Contains(req.Email, "@") || len(req.Password) < 8 {
		return Rider{}, ErrInvalidRequest
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return Rider{}, err
	}

	return s.repo.Create(ctx, Rider{
		Name:         req.Name,
		Email:        req.Email,
		PasswordHash: string(hash),
		Phone:        req.Phone,
	})
}

// Login verifies credentials and returns a signed JWT with its expiry.
func (s *Service) Login(ctx context.Context, email, password string) (string, time.Time, error) {
	rd, err := s.repo.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return "", time.Time{}, ErrInvalidCredentials
		}
		return "", time.Time{}, err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(rd.PasswordHash), []byte(password)); err != nil {
		return "", time.Time{}, ErrInvalidCredentials
	}

	return s.auth.GenerateToken(rd.ID, "rider")
}

// GetProfile returns the rider profile for the given ID.
func (s *Service) GetProfile(ctx context.Context, riderID string) (Rider, error) {
	return s.repo.GetByID(ctx, riderID)
}
