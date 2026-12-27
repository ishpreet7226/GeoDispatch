package driver

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func newTestGeoRepo(t *testing.T) *RedisGeoRepository {
	t.Helper()
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return NewRedisGeoRepository(client)
}

func TestUpdateLocation_SetsGeoAndHash(t *testing.T) {
	repo := newTestGeoRepo(t)
	ctx := context.Background()

	err := repo.UpdateLocation(ctx, LocationUpdate{
		DriverID:  "driver-1",
		Lat:       37.7749,
		Lng:       -122.4194,
		Vehicle:   "standard",
		Timestamp: time.Now(),
	})
	if err != nil {
		t.Fatalf("UpdateLocation: %v", err)
	}

	status, err := repo.client.HGet(ctx, "driver:driver-1", "status").Result()
	if err != nil {
		t.Fatalf("HGet status: %v", err)
	}
	if status != "online" {
		t.Fatalf("expected status online, got %q", status)
	}

	vehicle, err := repo.client.HGet(ctx, "driver:driver-1", "vehicle").Result()
	if err != nil {
		t.Fatalf("HGet vehicle: %v", err)
	}
	if vehicle != "standard" {
		t.Fatalf("expected vehicle standard, got %q", vehicle)
	}
}

func TestHeartbeatRespectsTripUntilTerminal(t *testing.T) {
	repo := newTestGeoRepo(t)
	ctx := context.Background()
	u := LocationUpdate{DriverID: "a", Timestamp: time.Now()}
	if err := repo.client.HSet(ctx, "driver:a", "status", "reserved", "trip_id", "request").Err(); err != nil {
		t.Fatal(err)
	}
	active := true
	repo.ReservationActive = func(_ context.Context, id string) (bool, error) {
		return active && id == "request", nil
	}
	for _, want := range []string{"reserved", "online"} {
		if err := repo.UpdateLocation(ctx, u); err != nil {
			t.Fatal(err)
		}
		if got := repo.client.HGet(ctx, "driver:a", "status").Val(); got != want {
			t.Fatalf("got %q, expected %q", got, want)
		}
		active = false
	}
}

func TestNearby_ReturnsOnlineDriversWithinRadius(t *testing.T) {
	repo := newTestGeoRepo(t)
	ctx := context.Background()

	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	// Driver A: close, online.
	must(repo.UpdateLocation(ctx, LocationUpdate{DriverID: "a", Lat: 37.7749, Lng: -122.4194, Timestamp: time.Now()}))
	// Driver B: close, but offline.
	must(repo.UpdateLocation(ctx, LocationUpdate{DriverID: "b", Lat: 37.7750, Lng: -122.4195, Timestamp: time.Now()}))
	must(repo.SetStatus(ctx, "b", "offline"))
	// Driver C: far away (~4500km), online.
	must(repo.UpdateLocation(ctx, LocationUpdate{DriverID: "c", Lat: -33.8688, Lng: 151.2093, Timestamp: time.Now()}))

	results, err := repo.Nearby(ctx, 37.7749, -122.4194, 5, 10)
	if err != nil {
		t.Fatalf("Nearby: %v", err)
	}

	if len(results) != 1 {
		t.Fatalf("expected 1 nearby driver, got %d: %+v", len(results), results)
	}
	if results[0].DriverID != "a" {
		t.Fatalf("expected driver a, got %s", results[0].DriverID)
	}
}

func TestRemoveDriver_ClearsGeoAndHash(t *testing.T) {
	repo := newTestGeoRepo(t)
	ctx := context.Background()

	if err := repo.UpdateLocation(ctx, LocationUpdate{DriverID: "a", Lat: 1, Lng: 1, Timestamp: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := repo.RemoveDriver(ctx, "a"); err != nil {
		t.Fatal(err)
	}

	results, err := repo.Nearby(ctx, 1, 1, 10, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 0 {
		t.Fatalf("expected no drivers after removal, got %+v", results)
	}

	if repo.client.Exists(ctx, "driver:a").Val() != 0 {
		t.Fatal("expected driver hash to be deleted")
	}
}
