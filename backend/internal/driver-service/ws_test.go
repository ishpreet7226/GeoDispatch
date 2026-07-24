package driver

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
)

// Prometheus metrics register on the global default registry, so a single
// shared instance is reused across this file's tests to avoid duplicate
// registration panics.
var (
	testWSMetricsOnce sync.Once
	testWSMetrics     *WSMetrics
)

func sharedTestWSMetrics() *WSMetrics {
	testWSMetricsOnce.Do(func() { testWSMetrics = NewWSMetrics() })
	return testWSMetrics
}

func newTestWSServer(t *testing.T) (*httptest.Server, *redis.Client, *Service) {
	t.Helper()
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })

	repo := newFakeRepo()
	repo.byID["driver-1"] = Driver{ID: "driver-1", Email: "john@example.com", VehicleType: "standard", Status: "online"}
	svc := NewService(repo, fakeTokenManager{}).WithGeo(NewRedisGeoRepository(client))

	hub := NewHub(sharedTestWSMetrics())
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	wsHandler := NewWSHandler(svc, hub, log)

	mux := http.NewServeMux()
	wsHandler.Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return srv, client, svc
}

func dialDriverWS(t *testing.T, srv *httptest.Server, token string) *websocket.Conn {
	t.Helper()
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/driver"
	header := http.Header{"Authorization": []string{"Bearer " + token}}
	conn, _, err := websocket.DefaultDialer.Dial(url, header)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestWSHandler_RejectsMissingAuth(t *testing.T) {
	srv, _, _ := newTestWSServer(t)
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/driver"

	_, resp, err := websocket.DefaultDialer.Dial(url, nil)
	if err == nil {
		t.Fatal("expected dial to fail without auth")
	}
	if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %+v", resp)
	}
}

func TestWSHandler_LocationUpdateWritesRedis(t *testing.T) {
	srv, redisClient, _ := newTestWSServer(t)
	conn := dialDriverWS(t, srv, "any-token")

	msg := wsInbound{Type: "location", Lat: 37.7749, Lng: -122.4194, Heading: 90, SpeedKMH: 20}
	if err := conn.WriteJSON(msg); err != nil {
		t.Fatalf("write: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		status, err := redisClient.HGet(context.Background(), "driver:driver-1", "status").Result()
		if err == nil && status == "online" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("timed out waiting for redis hash to reflect location update")
}

func TestWSHandler_CleanDisconnectMarksOffline(t *testing.T) {
	srv, redisClient, _ := newTestWSServer(t)
	conn := dialDriverWS(t, srv, "any-token")

	msg := wsInbound{Type: "location", Lat: 1, Lng: 1}
	if err := conn.WriteJSON(msg); err != nil {
		t.Fatalf("write: %v", err)
	}
	time.Sleep(50 * time.Millisecond)

	if err := conn.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		status, err := redisClient.HGet(context.Background(), "driver:driver-1", "status").Result()
		if err == nil && status == "offline" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("timed out waiting for driver to be marked offline after disconnect")
}
