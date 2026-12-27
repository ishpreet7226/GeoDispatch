package matching

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func newTestRepo(t *testing.T) (*RedisGeoLockRepository, *redis.Client) {
	t.Helper()
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return NewRedisGeoLockRepository(client), client
}

func seedDriver(t *testing.T, client *redis.Client, driverID string, lat, lng float64, status string, lastSeen time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := client.GeoAdd(ctx, geoIndexKey, &redis.GeoLocation{Name: driverID, Longitude: lng, Latitude: lat}).Err(); err != nil {
		t.Fatal(err)
	}
	if err := client.HSet(ctx, driverHashKey(driverID),
		"status", status,
		"last_seen", lastSeen.Unix(),
	).Err(); err != nil {
		t.Fatal(err)
	}
}

func TestFindCandidates_FiltersOfflineAndStale(t *testing.T) {
	repo, client := newTestRepo(t)
	ctx := context.Background()

	seedDriver(t, client, "online-fresh", 37.7749, -122.4194, "online", time.Now())
	seedDriver(t, client, "online-stale", 37.7750, -122.4195, "online", time.Now().Add(-60*time.Second))
	seedDriver(t, client, "offline", 37.7751, -122.4196, "offline", time.Now())

	candidates, err := repo.FindCandidates(ctx, 37.7749, -122.4194, 5, 10)
	if err != nil {
		t.Fatalf("FindCandidates: %v", err)
	}
	if len(candidates) != 1 || candidates[0].DriverID != "online-fresh" {
		t.Fatalf("expected only online-fresh, got %+v", candidates)
	}
}

func TestTryReserve_PreventsDoubleBooking(t *testing.T) {
	repo, _ := newTestRepo(t)
	ctx := context.Background()

	first, err := repo.TryReserve(ctx, "driver-1", "ride-1", 10*time.Second)
	if err != nil || !first {
		t.Fatalf("expected first reservation to succeed, got ok=%v err=%v", first, err)
	}

	second, err := repo.TryReserve(ctx, "driver-1", "ride-2", 10*time.Second)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if second {
		t.Fatal("expected second concurrent reservation to fail (double-booking prevention)")
	}
}

func TestReleaseCannotDeleteNewerReservation(t *testing.T) {
	repo, client := newTestRepo(t)
	ctx := context.Background()
	if ok, err := repo.TryReserve(ctx, "a", "new", time.Minute); err != nil || !ok {
		t.Fatal("reserve new request", err)
	}
	if err := repo.MarkReserved(ctx, "a", "new"); err != nil {
		t.Fatal(err)
	}
	if err := repo.ReleaseReservation(ctx, "a", "old"); err != nil {
		t.Fatal(err)
	}
	if client.Get(ctx, driverLockKey("a")).Val() != "new" || client.HGet(ctx, driverHashKey("a"), "status").Val() != "reserved" {
		t.Fatal("old request released a new reservation")
	}
}

func TestReleaseReservation_ReturnsDriverToPool(t *testing.T) {
	repo, client := newTestRepo(t)
	ctx := context.Background()

	if _, err := repo.TryReserve(ctx, "driver-1", "ride-1", 10*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkReserved(ctx, "driver-1", "ride-1"); err != nil {
		t.Fatal(err)
	}

	if err := repo.ReleaseReservation(ctx, "driver-1", "ride-1"); err != nil {
		t.Fatalf("ReleaseReservation: %v", err)
	}

	status, err := client.HGet(ctx, driverHashKey("driver-1"), "status").Result()
	if err != nil {
		t.Fatal(err)
	}
	if status != "online" {
		t.Fatalf("expected status online after release, got %q", status)
	}

	reacquired, err := repo.TryReserve(ctx, "driver-1", "ride-2", 10*time.Second)
	if err != nil || !reacquired {
		t.Fatalf("expected lock to be immediately reacquirable after release, got ok=%v err=%v", reacquired, err)
	}
}
