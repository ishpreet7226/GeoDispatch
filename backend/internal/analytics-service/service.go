package analytics

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/yourorg/geodispatch/pkg/events"
	"github.com/yourorg/geodispatch/pkg/kafka"
)

// locationSampleRate processes 1 in N driver.location_updated events for
// the demand-density heatmap, per docs/analytics-service.md's "sampled"
// consumption of that topic.
const locationSampleRate = 10

// Service aggregates Kafka events into the Repository, per
// docs/analytics-service.md.
type Service struct {
	repo    Repository
	metrics *Metrics

	locationSeen uint64
}

// NewService constructs a Service.
func NewService(repo Repository, m *Metrics) *Service {
	return &Service{repo: repo, metrics: m}
}

// HandleEnvelope dispatches a decoded Kafka envelope to the appropriate
// aggregation logic based on its event type. It implements
// kafka.HandlerFunc.
func (s *Service) HandleEnvelope(ctx context.Context, env kafka.Envelope) error {
	switch env.EventType {
	case events.TopicRideRequested:
		return s.handleRideRequested(ctx, env)
	case events.TopicRideUnmatched:
		return s.handleRideUnmatched(ctx, env)
	case events.TopicDriverReserved:
		return s.handleDriverReserved(ctx, env)
	case events.TopicTripCreated:
		return s.handleTripLifecycle(ctx, env, TripMetricsDelta{TripsMatched: 1})
	case events.TopicTripCompleted:
		return s.handleTripCompleted(ctx, env)
	case events.TopicTripCancelled:
		return s.handleTripLifecycle(ctx, env, TripMetricsDelta{TripsCancelled: 1})
	case events.TopicPricingUpdated:
		return s.handlePricingUpdated(ctx, env)
	case events.TopicDriverLocationUpdate:
		return s.handleDriverLocation(ctx, env)
	default:
		// trip.accepted, trip.started, driver.status_changed carry no
		// additional aggregation beyond what trip.created/completed and
		// ride.requested already capture.
		return nil
	}
}

func decodePayload[T any](env kafka.Envelope) (T, error) {
	var p T
	if err := json.Unmarshal(env.Payload, &p); err != nil {
		return p, fmt.Errorf("decode %s payload: %w", env.EventType, err)
	}
	return p, nil
}

func (s *Service) handleRideRequested(ctx context.Context, env kafka.Envelope) error {
	p, err := decodePayload[events.RideRequestedPayload](env)
	if err != nil {
		return err
	}
	region := regionOrDefault(p.RegionID)

	if err := s.repo.ApplyTripMetricsDelta(ctx, TripMetricsDelta{
		WindowStart:    windowStart(env.Timestamp),
		RegionID:       region,
		TripsRequested: 1,
	}); err != nil {
		return fmt.Errorf("apply trip metrics delta: %w", err)
	}

	if err := s.repo.RecordDemandRequest(ctx, region, env.Timestamp); err != nil {
		return fmt.Errorf("record demand request: %w", err)
	}

	if err := s.repo.RecordMatchStart(ctx, p.RideRequestID, region, env.Timestamp); err != nil {
		return fmt.Errorf("record match start: %w", err)
	}

	s.metrics.eventsProcessed.WithLabelValues(events.TopicRideRequested).Inc()
	return nil
}

func (s *Service) handleRideUnmatched(ctx context.Context, env kafka.Envelope) error {
	p, err := decodePayload[events.RideUnmatchedPayload](env)
	if err != nil {
		return err
	}
	// Consume the pending match-start row (if any) so it does not leak;
	// an unmatched ride never reaches driver.reserved.
	if _, _, ok, err := s.repo.TakeMatchStart(ctx, p.RideRequestID); err != nil {
		return fmt.Errorf("take match start: %w", err)
	} else if ok {
		s.metrics.eventsProcessed.WithLabelValues(events.TopicRideUnmatched).Inc()
	}
	return nil
}

func (s *Service) handleDriverReserved(ctx context.Context, env kafka.Envelope) error {
	p, err := decodePayload[events.DriverReservedPayload](env)
	if err != nil {
		return err
	}

	region, requestedAt, ok, err := s.repo.TakeMatchStart(ctx, p.RideRequestID)
	if err != nil {
		return fmt.Errorf("take match start: %w", err)
	}
	if !ok {
		// ride.requested was never observed (e.g. consumer started after
		// it); still record the reservation without a latency sample.
		region = defaultRegion
	}

	delta := TripMetricsDelta{WindowStart: windowStart(env.Timestamp), RegionID: region}
	if ok {
		latencyMs := float64(env.Timestamp.Sub(requestedAt).Milliseconds())
		delta.MatchingMsSum = latencyMs
		delta.MatchingMsCount = 1
	}
	if err := s.repo.ApplyTripMetricsDelta(ctx, delta); err != nil {
		return fmt.Errorf("apply trip metrics delta: %w", err)
	}

	s.metrics.eventsProcessed.WithLabelValues(events.TopicDriverReserved).Inc()
	return nil
}

func (s *Service) handleTripLifecycle(ctx context.Context, env kafka.Envelope, delta TripMetricsDelta) error {
	p, err := decodePayload[events.TripPayload](env)
	if err != nil {
		return err
	}
	delta.WindowStart = windowStart(env.Timestamp)
	delta.RegionID = regionOrDefault(p.RegionID)
	if err := s.repo.ApplyTripMetricsDelta(ctx, delta); err != nil {
		return fmt.Errorf("apply trip metrics delta: %w", err)
	}
	s.metrics.eventsProcessed.WithLabelValues(env.EventType).Inc()
	return nil
}

func (s *Service) handleTripCompleted(ctx context.Context, env kafka.Envelope) error {
	p, err := decodePayload[events.TripPayload](env)
	if err != nil {
		return err
	}
	delta := TripMetricsDelta{
		WindowStart:    windowStart(env.Timestamp),
		RegionID:       regionOrDefault(p.RegionID),
		TripsCompleted: 1,
	}
	if p.FinalFare != nil {
		delta.FareSum = *p.FinalFare
		delta.FareCount = 1
	}
	if err := s.repo.ApplyTripMetricsDelta(ctx, delta); err != nil {
		return fmt.Errorf("apply trip metrics delta: %w", err)
	}
	s.metrics.eventsProcessed.WithLabelValues(events.TopicTripCompleted).Inc()
	return nil
}

func (s *Service) handlePricingUpdated(ctx context.Context, env kafka.Envelope) error {
	p, err := decodePayload[events.PricingUpdatedPayload](env)
	if err != nil {
		return err
	}
	if err := s.repo.RecordSurge(ctx, regionOrDefault(p.RegionID), p.SurgeMultiplier, env.Timestamp); err != nil {
		return fmt.Errorf("record surge: %w", err)
	}
	s.metrics.eventsProcessed.WithLabelValues(events.TopicPricingUpdated).Inc()
	return nil
}

func (s *Service) handleDriverLocation(ctx context.Context, env kafka.Envelope) error {
	s.locationSeen++
	if s.locationSeen%locationSampleRate != 0 {
		return nil
	}
	if _, err := decodePayload[events.DriverLocationUpdatedPayload](env); err != nil {
		return err
	}
	if err := s.repo.RecordDemandDriverPing(ctx, defaultRegion, env.Timestamp); err != nil {
		return fmt.Errorf("record demand driver ping: %w", err)
	}
	s.metrics.eventsProcessed.WithLabelValues(events.TopicDriverLocationUpdate).Inc()
	return nil
}

func regionOrDefault(regionID string) string {
	if regionID == "" {
		return defaultRegion
	}
	return regionID
}

// Summary returns aggregated metrics over the trailing period, per GET
// /analytics/summary.
func (s *Service) Summary(ctx context.Context, period time.Duration) (Summary, error) {
	return s.repo.Summary(ctx, time.Now().Add(-period))
}

// SurgeHistory returns surge history for a region over the trailing
// period.
func (s *Service) SurgeHistory(ctx context.Context, regionID string, period time.Duration) ([]SurgeHistoryEntry, error) {
	return s.repo.SurgeHistory(ctx, regionID, time.Now().Add(-period))
}

// MatchingLatency returns matching latency percentiles over the trailing
// period.
func (s *Service) MatchingLatency(ctx context.Context, period time.Duration) (MatchingLatency, error) {
	return s.repo.MatchingLatency(ctx, time.Now().Add(-period))
}

// TripVolume returns trip volume over time for the trailing period.
func (s *Service) TripVolume(ctx context.Context, period time.Duration) ([]TripVolumePoint, error) {
	return s.repo.TripVolume(ctx, time.Now().Add(-period))
}
