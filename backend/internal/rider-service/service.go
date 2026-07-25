package rider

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

// EventPublisher publishes a rider-flow event keyed by the given partition
// key (rider_id or ride_request_id per docs/kafka.md's Topic Reference).
type EventPublisher interface {
	Publish(ctx context.Context, key string, env kafka.Envelope) error
}

// ErrInvalidRequest is returned when a request fails validation.
var ErrInvalidRequest = errors.New("invalid request")

// ErrInvalidCredentials is returned on login failure.
var ErrInvalidCredentials = errors.New("invalid credentials")

// ErrActiveRequestExists is returned when a rider submits a ride request
// while they already have a pending one, per docs/rider-service.md's
// idempotency check.
var ErrActiveRequestExists = errors.New("rider already has an active pending ride request")

// ErrRidesUnavailable is returned when ride request functionality has not
// been configured (WithRides was never called).
var ErrRidesUnavailable = errors.New("ride request functionality unavailable")

// ErrNotRideOwner is returned when a rider attempts to act on a ride
// request that does not belong to them.
var ErrNotRideOwner = errors.New("ride request does not belong to this rider")

// TokenManager generates and validates JWTs.
type TokenManager interface {
	GenerateToken(userID, role string) (string, time.Time, error)
	ValidateToken(tokenString string) (*auth.Claims, error)
}

// Service implements the Rider Service business logic.
type Service struct {
	repo      Repository
	auth      TokenManager
	rides     RideRequestRepository
	matching  MatchingClient
	publisher EventPublisher
	log       *slog.Logger
}

// NewService constructs a Service.
func NewService(repo Repository, tokenManager TokenManager) *Service {
	return &Service{repo: repo, auth: tokenManager, log: slog.Default()}
}

// WithRides attaches ride request persistence and the Matching Service
// client, returning the same Service for chaining.
func (s *Service) WithRides(rides RideRequestRepository, matching MatchingClient) *Service {
	s.rides = rides
	s.matching = matching
	return s
}

// WithEvents attaches a Kafka publisher used to emit ride.requested and
// ride.unmatched events alongside the existing synchronous matching call.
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

// SubmitRideRequest validates and persists a ride request, then
// synchronously asks the Matching Service to find and reserve a driver, per
// the ride request flow in docs/rider-service.md and
// docs/matching-service.md (with the Kafka ride.requested publish replaced
// by this direct call). Surge pricing is out of scope for this build, so
// surge_multiplier is always 1.0.
func (s *Service) SubmitRideRequest(ctx context.Context, riderID string, req SubmitRideRequest) (RideRequest, MatchResponse, error) {
	if s.rides == nil || s.matching == nil {
		return RideRequest{}, MatchResponse{}, ErrRidesUnavailable
	}
	if req.PickupLat < -90 || req.PickupLat > 90 || req.PickupLng < -180 || req.PickupLng > 180 ||
		req.DropoffLat < -90 || req.DropoffLat > 90 || req.DropoffLng < -180 || req.DropoffLng > 180 {
		return RideRequest{}, MatchResponse{}, ErrInvalidRequest
	}

	if _, err := s.rides.GetActivePendingForRider(ctx, riderID); err == nil {
		return RideRequest{}, MatchResponse{}, ErrActiveRequestExists
	} else if !errors.Is(err, ErrRideRequestNotFound) {
		return RideRequest{}, MatchResponse{}, err
	}

	vehicleType := req.VehicleType
	if vehicleType == "" {
		vehicleType = "standard"
	}

	rr, err := s.rides.Create(ctx, RideRequest{
		RiderID:         riderID,
		PickupLat:       req.PickupLat,
		PickupLng:       req.PickupLng,
		DropoffLat:      req.DropoffLat,
		DropoffLng:      req.DropoffLng,
		VehicleType:     vehicleType,
		SurgeMultiplier: 1.0,
	})
	if err != nil {
		return RideRequest{}, MatchResponse{}, err
	}

	s.publishEvent(ctx, events.TopicRideRequested, riderID, events.RideRequestedPayload{
		RideRequestID:   rr.ID,
		RiderID:         riderID,
		PickupLat:       rr.PickupLat,
		PickupLng:       rr.PickupLng,
		DropoffLat:      rr.DropoffLat,
		DropoffLng:      rr.DropoffLng,
		VehicleType:     rr.VehicleType,
		SurgeMultiplier: rr.SurgeMultiplier,
	})

	match, err := s.matching.Match(ctx, MatchRequest{
		RideRequestID:   rr.ID,
		RiderID:         riderID,
		PickupLat:       rr.PickupLat,
		PickupLng:       rr.PickupLng,
		DropoffLat:      rr.DropoffLat,
		DropoffLng:      rr.DropoffLng,
		VehicleType:     rr.VehicleType,
		SurgeMultiplier: rr.SurgeMultiplier,
	})
	if err != nil {
		// The ride request row remains "pending" so the rider can poll
		// GET /rides/:id and retry later; the Matching Service being
		// unreachable does not roll back the already-persisted request.
		return rr, MatchResponse{}, err
	}

	if !match.Matched {
		rr, err = s.rides.UpdateStatus(ctx, rr.ID, "unmatched", nil)
		s.publishEvent(ctx, events.TopicRideUnmatched, rr.ID, events.RideUnmatchedPayload{
			RideRequestID: rr.ID,
			RiderID:       riderID,
			Reason:        "no driver available",
		})
		return rr, match, err
	}

	rr, err = s.rides.UpdateStatus(ctx, rr.ID, "matched", map[string]any{
		"driver_id":   match.DriverID,
		"trip_id":     match.TripID,
		"trip_status": match.TripStatus,
		"eta_seconds": match.ETASeconds,
	})
	return rr, match, err
}

// CancelRideRequest cancels a rider's own ride request if it is still in a
// cancellable status (pending or matched), per docs/rider-service.md.
func (s *Service) CancelRideRequest(ctx context.Context, riderID, rideRequestID string) (RideRequest, error) {
	if s.rides == nil {
		return RideRequest{}, ErrRidesUnavailable
	}

	rr, err := s.rides.GetByID(ctx, rideRequestID)
	if err != nil {
		return RideRequest{}, err
	}
	if rr.RiderID != riderID {
		return RideRequest{}, ErrNotRideOwner
	}

	return s.rides.CancelIfCancellable(ctx, rideRequestID)
}

// GetRideStatus returns a rider's own ride request for status polling.
func (s *Service) GetRideStatus(ctx context.Context, riderID, rideRequestID string) (RideRequest, error) {
	if s.rides == nil {
		return RideRequest{}, ErrRidesUnavailable
	}

	rr, err := s.rides.GetByID(ctx, rideRequestID)
	if err != nil {
		return RideRequest{}, err
	}
	if rr.RiderID != riderID {
		return RideRequest{}, ErrNotRideOwner
	}
	return rr, nil
}
