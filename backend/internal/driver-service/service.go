package driver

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

// ErrInvalidStatus is returned when an availability status is not recognized.
var ErrInvalidStatus = errors.New("invalid status")

// TokenManager generates and validates JWTs.
type TokenManager interface {
	GenerateToken(userID, role string) (string, time.Time, error)
	ValidateToken(tokenString string) (*auth.Claims, error)
}

// Service implements the Driver Service business logic.
type Service struct {
	repo Repository
	auth TokenManager
}

// NewService constructs a Service.
func NewService(repo Repository, tokenManager TokenManager) *Service {
	return &Service{repo: repo, auth: tokenManager}
}

// Register hashes the password and creates a new driver account.
func (s *Service) Register(ctx context.Context, req RegisterRequest) (Driver, error) {
	if strings.TrimSpace(req.Name) == "" || !strings.Contains(req.Email, "@") || len(req.Password) < 8 {
		return Driver{}, ErrInvalidRequest
	}

	vehicleType := req.VehicleType
	if vehicleType == "" {
		vehicleType = "standard"
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return Driver{}, err
	}

	return s.repo.Create(ctx, Driver{
		Name:         req.Name,
		Email:        req.Email,
		PasswordHash: string(hash),
		Phone:        req.Phone,
		VehicleType:  vehicleType,
	})
}

// Login verifies credentials and returns a signed JWT with its expiry.
func (s *Service) Login(ctx context.Context, email, password string) (string, time.Time, error) {
	d, err := s.repo.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return "", time.Time{}, ErrInvalidCredentials
		}
		return "", time.Time{}, err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(d.PasswordHash), []byte(password)); err != nil {
		return "", time.Time{}, ErrInvalidCredentials
	}

	return s.auth.GenerateToken(d.ID, "driver")
}

// GetProfile returns the driver profile for the given ID.
func (s *Service) GetProfile(ctx context.Context, driverID string) (Driver, error) {
	return s.repo.GetByID(ctx, driverID)
}

// ToggleAvailability validates and persists a driver's availability status.
func (s *Service) ToggleAvailability(ctx context.Context, driverID, status string) error {
	if !ValidStatuses[status] {
		return ErrInvalidStatus
	}
	return s.repo.UpdateStatus(ctx, driverID, status)
}
