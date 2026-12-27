package matching

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/yourorg/geodispatch/pkg/events"
	"github.com/yourorg/geodispatch/pkg/kafka"
)

// EventPublisher publishes a matching-flow event keyed by the given
// partition key (driver_id or ride_request_id per docs/kafka.md's Topic
// Reference).
type EventPublisher interface {
	Publish(ctx context.Context, key string, env kafka.Envelope) error
}

// ErrNoDriverAvailable is returned when no driver could be matched after
// exhausting all retry attempts.
var ErrNoDriverAvailable = errors.New("no driver available")

// ErrInvalidRequest is returned when a match request fails validation.
var ErrInvalidRequest = errors.New("invalid request")

// Config tunes the matching algorithm described in
// docs/matching-service.md.
type Config struct {
	InitialRadiusKM  float64
	RadiusMultiplier float64
	MaxRetries       int
	RetryDelay       time.Duration
	CandidateCount   int
	LockTTL          time.Duration
}

// DefaultConfig returns the algorithm parameters documented in
// docs/matching-service.md.
func DefaultConfig() Config {
	return Config{
		InitialRadiusKM:  2.0,
		RadiusMultiplier: 1.5,
		MaxRetries:       3,
		RetryDelay:       5 * time.Second,
		CandidateCount:   10,
		LockTTL:          10 * time.Second,
	}
}

// Service implements the FindAndReserveDriver algorithm.
type Service struct {
	geo       GeoLockRepository
	trips     TripClient
	cfg       Config
	metrics   *Metrics
	log       *slog.Logger
	publisher EventPublisher
}

// NewService constructs a Service.
func NewService(geo GeoLockRepository, trips TripClient, cfg Config, m *Metrics, log *slog.Logger) *Service {
	return &Service{geo: geo, trips: trips, cfg: cfg, metrics: m, log: log}
}

// WithEvents attaches a Kafka publisher used to emit driver.reserved and
// ride.unmatched events alongside the existing synchronous Trip Service
// call.
func (s *Service) WithEvents(p EventPublisher) *Service {
	s.publisher = p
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

// FindAndReserveDriver searches for the nearest available driver, expanding
// the search radius and retrying up to cfg.MaxRetries times, atomically
// reserving the first driver it can lock and creating the trip record. It
// implements the algorithm in docs/matching-service.md, with the Kafka
// publish steps replaced by a synchronous call to the Trip Service.
func (s *Service) FindAndReserveDriver(ctx context.Context, req RideRequest) (MatchResult, error) {
	if req.RideRequestID == "" || req.RiderID == "" {
		return MatchResult{}, ErrInvalidRequest
	}
	if req.PickupLat < -90 || req.PickupLat > 90 || req.PickupLng < -180 || req.PickupLng > 180 {
		return MatchResult{}, ErrInvalidRequest
	}

	start := time.Now()
	result, err := s.attemptMatch(ctx, req)
	s.metrics.matchLatency.Observe(time.Since(start).Seconds())
	if err != nil {
		if errors.Is(err, ErrNoDriverAvailable) {
			s.metrics.matchFailure.Inc()
			s.metrics.unmatchedRidesTotal.Inc()
			s.publishEvent(ctx, events.TopicRideUnmatched, req.RideRequestID, events.RideUnmatchedPayload{
				RideRequestID: req.RideRequestID,
				RiderID:       req.RiderID,
				Reason:        "no driver available",
			})
		}
		return MatchResult{}, err
	}
	s.metrics.matchSuccess.Inc()
	return result, nil
}

func (s *Service) attemptMatch(ctx context.Context, req RideRequest) (MatchResult, error) {
	radius := s.cfg.InitialRadiusKM

	for attempt := 1; attempt <= s.cfg.MaxRetries; attempt++ {
		result, matched, err := s.tryRadius(ctx, req, radius)
		if err != nil {
			return MatchResult{}, err
		}
		if matched {
			return result, nil
		}

		s.metrics.retryTotal.WithLabelValues(strconv.Itoa(attempt)).Inc()
		radius *= s.cfg.RadiusMultiplier

		if attempt < s.cfg.MaxRetries {
			select {
			case <-ctx.Done():
				return MatchResult{}, ctx.Err()
			case <-time.After(s.cfg.RetryDelay):
			}
		}
	}

	return MatchResult{}, ErrNoDriverAvailable
}

// tryRadius runs one search-and-reserve pass at the given radius, returning
// the first successfully reserved driver, if any.
func (s *Service) tryRadius(ctx context.Context, req RideRequest, radiusKm float64) (MatchResult, bool, error) {
	searchStart := time.Now()
	candidates, err := s.geo.FindCandidates(ctx, req.PickupLat, req.PickupLng, radiusKm, s.cfg.CandidateCount)
	s.metrics.georadiusDuration.Observe(time.Since(searchStart).Seconds())
	if err != nil {
		return MatchResult{}, false, fmt.Errorf("find candidates: %w", err)
	}

	for _, candidate := range candidates {
		if req.VehicleType != "" && candidate.Vehicle != "" && req.VehicleType != candidate.Vehicle {
			continue
		}
		acquired, err := s.geo.TryReserve(ctx, candidate.DriverID, req.RideRequestID, s.cfg.LockTTL)
		if err != nil {
			s.log.Error("lock acquisition error", "driver_id", candidate.DriverID, "error", err)
			continue
		}
		if !acquired {
			s.metrics.lockAcquisitionFail.Inc()
			continue
		}
		s.metrics.lockAcquisitionOK.Inc()

		if err := s.geo.MarkReserved(ctx, candidate.DriverID, req.RideRequestID); err != nil {
			s.log.Error("mark reserved failed", "driver_id", candidate.DriverID, "error", err)
			continue
		}

		trip, err := s.trips.CreateTrip(ctx, CreateTripRequest{
			RideRequestID:   req.RideRequestID,
			RiderID:         req.RiderID,
			DriverID:        candidate.DriverID,
			PickupLat:       req.PickupLat,
			PickupLng:       req.PickupLng,
			DropoffLat:      req.DropoffLat,
			DropoffLng:      req.DropoffLng,
			SurgeMultiplier: req.SurgeMultiplier,
		})
		if err != nil {
			if releaseErr := s.geo.ReleaseReservation(ctx, candidate.DriverID, req.RideRequestID); releaseErr != nil {
				s.log.Error("release reservation failed", "driver_id", candidate.DriverID, "error", releaseErr)
			}
			return MatchResult{}, false, fmt.Errorf("create trip: %w", err)
		}

		s.publishEvent(ctx, events.TopicDriverReserved, candidate.DriverID, events.DriverReservedPayload{
			DriverID:      candidate.DriverID,
			RideRequestID: req.RideRequestID,
			RiderID:       req.RiderID,
			TripID:        trip.ID,
			DistanceKM:    candidate.DistanceKM,
			ETASeconds:    EstimateETASeconds(candidate.DistanceKM),
		})

		return MatchResult{
			DriverID:   candidate.DriverID,
			DistanceKM: candidate.DistanceKM,
			ETASeconds: EstimateETASeconds(candidate.DistanceKM),
			Trip:       trip,
		}, true, nil
	}

	return MatchResult{}, false, nil
}

// EstimateETASeconds implements the simplified speed model documented in
// docs/matching-service.md: a flat 25 km/h urban average with a 20% traffic
// buffer. Production systems should use a routing API instead.
func EstimateETASeconds(distanceKM float64) int {
	const avgSpeedKMH = 25.0
	const trafficBuffer = 1.2
	seconds := (distanceKM / avgSpeedKMH) * 3600 * trafficBuffer
	return int(seconds)
}
