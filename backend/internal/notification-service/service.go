package notification

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/yourorg/geodispatch/pkg/events"
	"github.com/yourorg/geodispatch/pkg/kafka"
)

// Service routes decoded Kafka envelopes to the correct WebSocket
// client(s) via Hub, per docs/notification-service.md.
type Service struct {
	hub     *Hub
	metrics *WSMetrics
}

// NewService constructs a Service.
func NewService(hub *Hub, m *WSMetrics) *Service {
	return &Service{hub: hub, metrics: m}
}

// HandleEnvelope dispatches a decoded Kafka envelope to the appropriate
// client(s). It implements kafka.HandlerFunc.
func (s *Service) HandleEnvelope(ctx context.Context, env kafka.Envelope) error {
	defer s.metrics.kafkaEventsProcessed.WithLabelValues(env.EventType).Inc()

	switch env.EventType {
	case events.TopicTripCreated:
		return s.handleTripCreated(ctx, env)
	case events.TopicTripAccepted:
		return s.handleTripStatus(ctx, env, "trip.accepted")
	case events.TopicTripStarted:
		return s.handleTripStatus(ctx, env, "trip.started")
	case events.TopicTripCompleted:
		return s.handleTripStatus(ctx, env, "trip.completed")
	case events.TopicTripCancelled:
		return s.handleTripStatus(ctx, env, "trip.cancelled")
	case events.TopicRideUnmatched:
		return s.handleRideUnmatched(ctx, env)
	case events.TopicDriverReserved:
		return s.handleDriverReserved(ctx, env)
	default:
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

func (s *Service) push(ctx context.Context, userID string, msg outbound) {
	body, err := json.Marshal(msg)
	if err != nil {
		return
	}
	s.hub.Push(ctx, userID, body)
}

func (s *Service) handleTripCreated(ctx context.Context, env kafka.Envelope) error {
	p, err := decodePayload[events.TripPayload](env)
	if err != nil {
		return err
	}

	fareEstimate := 0.0
	if p.FinalFare != nil {
		fareEstimate = *p.FinalFare
	}

	s.push(ctx, p.DriverID, outbound{
		Event:     events.TopicTripCreated,
		TripID:    p.TripID,
		Timestamp: env.Timestamp,
		Payload: tripCreatedDriverPayload{
			RiderID:      p.RiderID,
			PickupLat:    p.PickupLat,
			PickupLng:    p.PickupLng,
			DropoffLat:   p.DropoffLat,
			DropoffLng:   p.DropoffLng,
			FareEstimate: fareEstimate,
			Surge:        p.SurgeMultiplier,
		},
	})
	s.push(ctx, p.RiderID, outbound{
		Event:     events.TopicTripCreated,
		TripID:    p.TripID,
		Timestamp: env.Timestamp,
		Payload: tripCreatedRiderPayload{
			DriverID:     p.DriverID,
			FareEstimate: fareEstimate,
		},
	})
	return nil
}

func (s *Service) handleTripStatus(ctx context.Context, env kafka.Envelope, eventName string) error {
	p, err := decodePayload[events.TripPayload](env)
	if err != nil {
		return err
	}

	payload := tripStatusPayload{Status: p.Status, FinalFare: p.FinalFare}
	s.push(ctx, p.RiderID, outbound{Event: eventName, TripID: p.TripID, Timestamp: env.Timestamp, Payload: payload})
	s.push(ctx, p.DriverID, outbound{Event: eventName, TripID: p.TripID, Timestamp: env.Timestamp, Payload: payload})
	return nil
}

func (s *Service) handleRideUnmatched(ctx context.Context, env kafka.Envelope) error {
	p, err := decodePayload[events.RideUnmatchedPayload](env)
	if err != nil {
		return err
	}
	s.push(ctx, p.RiderID, outbound{
		Event:         events.TopicRideUnmatched,
		RideRequestID: p.RideRequestID,
		Timestamp:     env.Timestamp,
		Payload:       rideUnmatchedPayload{Message: "No drivers available nearby. Please try again."},
	})
	return nil
}

func (s *Service) handleDriverReserved(ctx context.Context, env kafka.Envelope) error {
	p, err := decodePayload[events.DriverReservedPayload](env)
	if err != nil {
		return err
	}
	s.push(ctx, p.DriverID, outbound{
		Event:     events.TopicDriverReserved,
		TripID:    p.TripID,
		Timestamp: env.Timestamp,
		Payload: map[string]any{
			"ride_request_id": p.RideRequestID,
			"eta_seconds":     p.ETASeconds,
			"distance_km":     p.DistanceKM,
		},
	})
	return nil
}
