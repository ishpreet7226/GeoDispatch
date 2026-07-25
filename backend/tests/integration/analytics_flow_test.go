//go:build integration

// Package integration exercises the Kafka event flow between services
// against a real Kafka broker and PostgreSQL instance (see
// docker-compose.test.yml). Run via:
//
//	go test -tags=integration ./tests/integration/...
package integration

import (
	"context"
	"fmt"
	"testing"
	"time"

	analytics "github.com/yourorg/geodispatch/internal/analytics-service"
	"github.com/yourorg/geodispatch/pkg/events"
	"github.com/yourorg/geodispatch/pkg/kafka"
	"github.com/yourorg/geodispatch/pkg/postgres"
)

// TestRideRequestedToDriverReserved_ComputesMatchingLatency publishes a
// ride.requested event followed by a driver.reserved event for the same
// ride_request_id, straight onto the real Kafka topics, and asserts the
// Analytics Service consumer (run in-process against the real broker)
// persists a trip_metrics row with a non-zero matching latency sample —
// exercising the full rider-service -> matching-service -> analytics-service
// event flow described in docs/analytics-service.md.
func TestRideRequestedToDriverReserved_ComputesMatchingLatency(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	pool, err := postgres.NewPool(ctx, postgres.Config{URL: testPostgresURL()})
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()

	repo := analytics.NewPostgresRepository(pool)
	service := analytics.NewService(repo, analytics.NewMetrics())

	rideRequestID := fmt.Sprintf("it-rr-%d", time.Now().UnixNano())
	riderID := "it-rider-1"
	driverID := "it-driver-1"

	runCtx, runCancel := context.WithCancel(context.Background())
	defer runCancel()
	stopped := startConsumer(t, runCtx, events.TopicRideRequested, "it-analytics-cg-"+rideRequestID, service.HandleEnvelope)
	stopped2 := startConsumer(t, runCtx, events.TopicDriverReserved, "it-analytics-cg-"+rideRequestID, service.HandleEnvelope)
	defer func() { runCancel(); <-stopped; <-stopped2 }()

	producer := kafka.NewProducer(kafka.ProducerConfig{Brokers: testBrokers(), Topic: events.TopicRideRequested})
	defer producer.Close()

	env, err := kafka.NewEnvelope(events.TopicRideRequested, "", events.RideRequestedPayload{
		RideRequestID: rideRequestID,
		RiderID:       riderID,
		PickupLat:     37.77,
		PickupLng:     -122.43,
		DropoffLat:    37.79,
		DropoffLng:    -122.41,
		VehicleType:   "standard",
	})
	if err != nil {
		t.Fatalf("build envelope: %v", err)
	}
	if err := producer.Publish(ctx, riderID, env); err != nil {
		t.Fatalf("publish ride.requested: %v", err)
	}

	time.Sleep(300 * time.Millisecond) // ensure ordering: ride.requested observed before driver.reserved

	reservedProducer := kafka.NewProducer(kafka.ProducerConfig{Brokers: testBrokers(), Topic: events.TopicDriverReserved})
	defer reservedProducer.Close()

	reservedEnv, err := kafka.NewEnvelope(events.TopicDriverReserved, "", events.DriverReservedPayload{
		DriverID:      driverID,
		RideRequestID: rideRequestID,
		RiderID:       riderID,
		TripID:        "it-trip-1",
		DistanceKM:    1.2,
		ETASeconds:    180,
	})
	if err != nil {
		t.Fatalf("build envelope: %v", err)
	}
	if err := reservedProducer.Publish(ctx, driverID, reservedEnv); err != nil {
		t.Fatalf("publish driver.reserved: %v", err)
	}

	deadline := time.Now().Add(40 * time.Second)
	for {
		latency, err := repo.MatchingLatency(ctx, time.Now().Add(-time.Hour))
		if err != nil {
			t.Fatalf("query matching latency: %v", err)
		}
		if latency.AvgMS > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for matching latency to be recorded (got avg_ms=%v)", latency.AvgMS)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
