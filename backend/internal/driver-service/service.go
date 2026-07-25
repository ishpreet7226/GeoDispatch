package driver

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/yourorg/geodispatch/pkg/auth"
	"github.com/yourorg/geodispatch/pkg/events"
	"github.com/yourorg/geodispatch/pkg/kafka"
)

// EventPublisher publishes a driver-flow event keyed by driver_id, per
// docs/kafka.md's Topic Reference.
type EventPublisher interface {
	Publish(ctx context.Context, key string, env kafka.Envelope) error
}

// ErrInvalidRequest is returned when a request fails validation.
var ErrInvalidRequest = errors.New("invalid request")

// ErrInvalidCredentials is returned on login failure.
var ErrInvalidCredentials = errors.New("invalid credentials")

// ErrInvalidStatus is returned when an availability status is not recognized.
var ErrInvalidStatus = errors.New("invalid status")

// ErrInvalidLocation is returned when a location update fails validation.
var ErrInvalidLocation = errors.New("invalid location")

// ErrGeoUnavailable is returned when a geospatial operation is requested but
// no GeoRepository has been configured.
var ErrGeoUnavailable = errors.New("geo repository unavailable")

// TokenManager generates and validates JWTs.
type TokenManager interface {
	GenerateToken(userID, role string) (string, time.Time, error)
	ValidateToken(tokenString string) (*auth.Claims, error)
}

// Service implements the Driver Service business logic.
type Service struct {
	repo      Repository
	auth      TokenManager
	geo       GeoRepository
	publisher EventPublisher
	log       *slog.Logger
}

// NewService constructs a Service.
func NewService(repo Repository, tokenManager TokenManager) *Service {
	return &Service{repo: repo, auth: tokenManager, log: slog.Default()}
}

// WithGeo attaches a GeoRepository for location updates and nearby lookups,
// returning the same Service for chaining.
func (s *Service) WithGeo(geo GeoRepository) *Service {
	s.geo = geo
	return s
}

// WithEvents attaches a Kafka publisher used to emit driver.location_updated
// and driver.status_changed events, returning the same Service for
// chaining.
func (s *Service) WithEvents(p EventPublisher, log *slog.Logger) *Service {
	s.publisher = p
	if log != nil {
		s.log = log
	}
	return s
}

func (s *Service) publishEvent(ctx context.Context, eventType, key string, payload any) {
	if s.publisher == nil {
		return
	}
	env, err := kafka.NewEnvelope(eventType, "", payload)
	if err != nil {
		s.log.Error("build event envelope failed", "event_type", eventType, "error", err)
		return
	}
	if err := s.publisher.Publish(ctx, key, env); err != nil {
		s.log.Error("publish event failed", "event_type", eventType, "error", err)
	}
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
// The Redis-backed geo state is best-effort: a Redis failure does not fail
// the request, matching the failure-handling contract in docs/redis.md.
func (s *Service) ToggleAvailability(ctx context.Context, driverID, status string) error {
	if !ValidStatuses[status] {
		return ErrInvalidStatus
	}
	if err := s.repo.UpdateStatus(ctx, driverID, status); err != nil {
		return err
	}

	s.publishEvent(ctx, events.TopicDriverStatusChanged, driverID, events.DriverStatusChangedPayload{
		DriverID: driverID,
		Status:   status,
	})

	if s.geo == nil {
		return nil
	}
	if status == "offline" {
		_ = s.geo.RemoveDriver(ctx, driverID)
	} else {
		_ = s.geo.SetStatus(ctx, driverID, status)
	}
	return nil
}

// RecordLocation validates and persists a driver location heartbeat to the
// Redis GEO index.
func (s *Service) RecordLocation(ctx context.Context, u LocationUpdate) error {
	if u.Lat < -90 || u.Lat > 90 || u.Lng < -180 || u.Lng > 180 {
		return ErrInvalidLocation
	}
	if s.geo == nil {
		return ErrGeoUnavailable
	}
	if u.Timestamp.IsZero() {
		u.Timestamp = time.Now()
	}
	s.publishEvent(ctx, events.TopicDriverLocationUpdate, u.DriverID, events.DriverLocationUpdatedPayload{
		DriverID: u.DriverID,
		Lat:      u.Lat,
		Lng:      u.Lng,
		Heading:  u.Heading,
		SpeedKMH: u.SpeedKMH,
	})
	return s.geo.UpdateLocation(ctx, u)
}

// MarkDisconnected flags a driver as offline in Redis without removing it
// from the GEO index or touching its persisted Postgres status, so a
// reconnect within the 60s hash TTL resumes cleanly. Called on WebSocket
// close (clean disconnect or heartbeat timeout), per docs/websocket.md.
func (s *Service) MarkDisconnected(ctx context.Context, driverID string) error {
	if s.geo == nil {
		return nil
	}
	return s.geo.SetStatus(ctx, driverID, "offline")
}

// NearbyDrivers returns online drivers within radiusKm of (lat, lng),
// nearest first, capped at count results.
func (s *Service) NearbyDrivers(ctx context.Context, lat, lng, radiusKm float64, count int) ([]NearbyDriver, error) {
	if s.geo == nil {
		return nil, ErrGeoUnavailable
	}
	return s.geo.Nearby(ctx, lat, lng, radiusKm, count)
}
