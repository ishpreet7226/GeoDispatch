//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	notification "github.com/yourorg/geodispatch/internal/notification-service"
	"github.com/yourorg/geodispatch/pkg/events"
	"github.com/yourorg/geodispatch/pkg/kafka"
)

// TestTripCreatedFansOutToRiderAndDriver publishes a real trip.created
// event and verifies the Notification Service's consumer pipeline (real
// Kafka broker, in-process Hub without Redis) pushes a message to both the
// rider's and the driver's locally-registered WebSocket send buffer, per
// docs/notification-service.md's "trip.created" fan-out.
func TestTripCreatedFansOutToRiderAndDriver(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	wsMetrics := notification.NewWSMetrics()
	hub := notification.NewHub(nil, wsMetrics, noopLogger())
	riderID := fmt.Sprintf("it-rider-%d", time.Now().UnixNano())
	driverID := fmt.Sprintf("it-driver-%d", time.Now().UnixNano())
	riderCh := hub.RegisterTestClient(riderID)
	driverCh := hub.RegisterTestClient(driverID)

	service := notification.NewService(hub, wsMetrics)

	runCtx, runCancel := context.WithCancel(context.Background())
	defer runCancel()
	group := fmt.Sprintf("it-notify-cg-%d", time.Now().UnixNano())
	done := startConsumer(t, runCtx, events.TopicTripCreated, group, service.HandleEnvelope)
	defer func() { runCancel(); <-done }()

	producer := kafka.NewProducer(kafka.ProducerConfig{Brokers: testBrokers(), Topic: events.TopicTripCreated})
	defer producer.Close()

	env, err := kafka.NewEnvelope(events.TopicTripCreated, "", events.TripPayload{
		TripID:   "it-trip-notify-1",
		RiderID:  riderID,
		DriverID: driverID,
		Status:   "accepted",
	})
	if err != nil {
		t.Fatalf("build envelope: %v", err)
	}
	if err := producer.Publish(ctx, "it-trip-notify-1", env); err != nil {
		t.Fatalf("publish trip.created: %v", err)
	}

	assertReceivesEvent(t, riderCh, events.TopicTripCreated)
	assertReceivesEvent(t, driverCh, events.TopicTripCreated)
}

func assertReceivesEvent(t *testing.T, ch <-chan []byte, wantEvent string) {
	t.Helper()
	select {
	case msg := <-ch:
		var decoded struct {
			Event string `json:"event"`
		}
		if err := json.Unmarshal(msg, &decoded); err != nil {
			t.Fatalf("decode pushed message: %v", err)
		}
		if decoded.Event != wantEvent {
			t.Fatalf("got event %q, want %q", decoded.Event, wantEvent)
		}
	case <-time.After(15 * time.Second):
		t.Fatalf("timed out waiting for %q push", wantEvent)
	}
}
