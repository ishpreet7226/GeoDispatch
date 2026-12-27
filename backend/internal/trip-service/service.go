package trip

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/yourorg/geodispatch/pkg/events"
	"github.com/yourorg/geodispatch/pkg/kafka"
)

// ErrInvalidRequest is returned when a request fails validation.
var ErrInvalidRequest = errors.New("invalid request")

// ErrInvalidTransition is returned when a status transition is not allowed
// from the trip's current status, per the state machine in
// docs/trip-service.md.
var ErrInvalidTransition = errors.New("invalid trip status transition")

// ErrForbidden is returned when the acting user is not a party to the trip,
// or the transition requires a role (driver) they do not hold.
var ErrForbidden = errors.New("actor not permitted to perform this transition")

const defaultHistoryLimit = 20

// EventPublisher publishes a trip lifecycle event keyed by trip_id, per
// docs/kafka.md's Topic Reference.
type EventPublisher interface {
	Publish(ctx context.Context, key string, env kafka.Envelope) error
}

// Service implements Trip Service business logic.
type Service struct {
	repo      Repository
	metrics   *Metrics
	publisher EventPublisher
	log       *slog.Logger
}

// NewService constructs a Service.
func NewService(repo Repository, m *Metrics) *Service {
	return &Service{repo: repo, metrics: m, log: slog.Default()}
}

// WithEvents attaches a Kafka publisher used to emit trip.* lifecycle
// events. Without it, Service operates purely via its synchronous REST
// API, as it does today.
func (s *Service) WithEvents(p EventPublisher, log *slog.Logger) *Service {
	s.publisher = p
	if log != nil {
		s.log = log
	}
	return s
}

func (s *Service) publishTripEvent(ctx context.Context, eventType string, t Trip) {
	if s.publisher == nil {
		return
	}
	payload := events.TripPayload{
		TripID:          t.ID,
		RideRequestID:   t.RideRequestID,
		RiderID:         t.RiderID,
		DriverID:        t.DriverID,
		Status:          t.Status,
		PickupLat:       t.PickupLat,
		PickupLng:       t.PickupLng,
		DropoffLat:      t.DropoffLat,
		DropoffLng:      t.DropoffLng,
		SurgeMultiplier: t.SurgeMultiplier,
		FinalFare:       t.FinalFare,
	}
	if t.CancelReason != nil {
		payload.CancelReason = *t.CancelReason
	}
	env, err := kafka.NewEnvelope(eventType, "", payload)
	if err != nil {
		s.log.Error("build trip event envelope failed", "trip_id", t.ID, "event_type", eventType, "error", err)
		return
	}
	if err := s.publisher.Publish(ctx, t.ID, env); err != nil {
		s.log.Error("publish trip event failed", "trip_id", t.ID, "event_type", eventType, "error", err)
	}
}

// CreateTrip creates a trip record for a matched ride request. Called by
// the Matching Service in place of the driver.reserved Kafka consumer
// described in docs/trip-service.md; the underlying INSERT is idempotent.
func (s *Service) CreateTrip(ctx context.Context, req CreateTripRequest) (Trip, error) {
	if req.RideRequestID == "" || req.RiderID == "" || req.DriverID == "" {
		return Trip{}, ErrInvalidRequest
	}

	t, err := s.repo.Create(ctx, req)
	if err != nil {
		return Trip{}, err
	}
	s.metrics.tripsCreated.Inc()
	s.publishTripEvent(ctx, events.TopicTripCreated, t)
	// The trip is created directly in "accepted" status (the Matching
	// Service has already reserved the driver), so trip.accepted fires
	// alongside trip.created rather than from a later transition.
	s.publishTripEvent(ctx, events.TopicTripAccepted, t)
	return t, nil
}

// GetTrip returns a trip by ID.
func (s *Service) GetTrip(ctx context.Context, id string) (Trip, error) {
	return s.repo.GetByID(ctx, id)
}

// ListHistory returns a paginated, most-recent-first page of trips for the
// given user, optionally filtered by status.
func (s *Service) ListHistory(ctx context.Context, userID, role, status string, limit, offset int) ([]Trip, int, error) {
	if limit <= 0 {
		limit = defaultHistoryLimit
	}
	if offset < 0 {
		offset = 0
	}
	return s.repo.ListForUser(ctx, userID, role, status, limit, offset)
}

// TransitionStatus validates and applies a trip status transition on
// behalf of actorID/actorRole, computing the final fare on completion.
func (s *Service) TransitionStatus(ctx context.Context, tripID, actorID, actorRole, newStatus, cancelReason string) (Trip, error) {
	if !ValidStatuses[newStatus] {
		return Trip{}, ErrInvalidRequest
	}

	current, err := s.repo.GetByID(ctx, tripID)
	if err != nil {
		return Trip{}, err
	}

	if !ValidTransitions[current.Status][newStatus] {
		return Trip{}, ErrInvalidTransition
	}
	if err := authorizeTransition(current, actorID, actorRole, newStatus); err != nil {
		return Trip{}, err
	}

	update := StatusUpdate{
		ID:             tripID,
		CurrentStatus:  current.Status,
		NewStatus:      newStatus,
		CurrentVersion: current.Version,
		CancelReason:   cancelReason,
	}

	if newStatus == "completed" {
		fare := s.computeFinalFare(current)
		update.FinalFare = &fare
	}

	updated, err := s.repo.UpdateStatus(ctx, update)
	if err != nil {
		if errors.Is(err, ErrConflict) {
			s.metrics.optimisticLockConflicts.Inc()
		}
		return Trip{}, err
	}

	s.metrics.stateTransitions.WithLabelValues(current.Status, newStatus).Inc()
	switch newStatus {
	case "in_progress":
		s.publishTripEvent(ctx, events.TopicTripStarted, updated)
	case "completed":
		s.metrics.tripsCompleted.Inc()
		if updated.AcceptedAt != nil && updated.CompletedAt != nil {
			s.metrics.tripDuration.Observe(updated.CompletedAt.Sub(*updated.AcceptedAt).Seconds())
		}
		if updated.FinalFare != nil {
			s.metrics.fareAmount.Observe(*updated.FinalFare)
		}
		s.publishTripEvent(ctx, events.TopicTripCompleted, updated)
	case "cancelled":
		s.metrics.tripsCancelled.Inc()
		s.publishTripEvent(ctx, events.TopicTripCancelled, updated)
	}

	return updated, nil
}

// computeFinalFare implements the fare formula in docs/trip-service.md
// using the trip's straight-line pickup/dropoff distance and elapsed time
// since the trip started.
func (s *Service) computeFinalFare(t Trip) float64 {
	distanceKM := HaversineKM(t.PickupLat, t.PickupLng, t.DropoffLat, t.DropoffLng)
	durationMin := 0.0
	if t.StartedAt != nil {
		durationMin = time.Since(*t.StartedAt).Minutes()
	}
	return ComputeFare(distanceKM, durationMin, t.SurgeMultiplier)
}

// authorizeTransition enforces that the actor is a party to the trip, and
// that transitions requiring the driver's role are only performed by the
// trip's driver (per the Actor column in docs/trip-service.md).
func authorizeTransition(t Trip, actorID, actorRole, newStatus string) error {
	if !(actorRole == "rider" && actorID == t.RiderID || actorRole == "driver" && actorID == t.DriverID) {
		return ErrForbidden
	}
	switch newStatus {
	case "in_progress", "completed":
		if actorRole != "driver" || actorID != t.DriverID {
			return ErrForbidden
		}
	case "cancelled":
		// Either party (driver or rider) may cancel.
	}
	return nil
}

// ValidStatuses are the trip statuses a client may request via PATCH
// /trips/:id/status.
var ValidStatuses = map[string]bool{
	"in_progress": true,
	"completed":   true,
	"cancelled":   true,
}
