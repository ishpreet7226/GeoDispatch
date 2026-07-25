//go:build integration

package integration

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	pricing "github.com/yourorg/geodispatch/internal/pricing-service"
)

// uuidStr returns a deterministic fake UUID string from an integer.
func uuidStr(n int) string {
	return fmt.Sprintf("00000000-0000-0000-0000-%012d", n)
}

// TestPricingSurgeComputation verifies that the Pricing Service computes a
// surge multiplier > 1.4 when demand significantly exceeds supply and that
// the result is cached in Redis, per docs/testing.md's
// "Test: Surge Pricing Computation".
func TestPricingSurgeComputation(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("start miniredis: %v", err)
	}
	defer mr.Close()

	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()

	repo := pricing.NewRedisRepository(rdb)
	m := pricing.NewMetrics()
	svc := pricing.NewService(repo, nil, nil, m, noopLogger())

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	regionID := "9q8yy"

	// Inject 20 ride requests — high demand.
	for i := 0; i < 20; i++ {
		if err := repo.RecordRideRequest(ctx, regionID, uuidStr(i)); err != nil {
			t.Fatalf("record request %d: %v", i, err)
		}
	}

	// Set 2 online drivers — low supply.
	for i := 0; i < 2; i++ {
		if err := repo.AddDriverToRegion(ctx, regionID, uuidStr(100+i)); err != nil {
			t.Fatalf("add driver %d: %v", i, err)
		}
	}

	// demand_rate = 20/5 = 4, ratio = 4/2 = 2.0 → multiplier = 2.0
	result := svc.GetSurgeMultiplier(ctx, regionID)
	if result.Multiplier < 1.4 {
		t.Errorf("expected surge > 1.4, got %.4f", result.Multiplier)
	}
	if result.Multiplier > 3.5 {
		t.Errorf("surge exceeded 3.5 cap: %.4f", result.Multiplier)
	}

	// Confirm the result is now cached.
	cached, hit, err := repo.GetCachedMultiplier(ctx, regionID)
	if err != nil {
		t.Fatalf("get cached multiplier: %v", err)
	}
	if !hit {
		t.Error("expected cache hit after GetSurgeMultiplier")
	}
	if cached != result.Multiplier {
		t.Errorf("cached %.4f != computed %.4f", cached, result.Multiplier)
	}
}

// TestPricingFallbackOnRedisFailure verifies that when Redis is unavailable
// the service returns the in-memory fallback (1.0 when no prior computation).
func TestPricingFallbackOnRedisFailure(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("start miniredis: %v", err)
	}
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()

	repo := pricing.NewRedisRepository(rdb)
	m := pricing.NewMetrics()
	svc := pricing.NewService(repo, nil, nil, m, noopLogger())

	// Kill redis before the call.
	mr.Close()

	result := svc.GetSurgeMultiplier(context.Background(), "broken-region")
	if result.Multiplier != 1.0 {
		t.Errorf("expected fallback 1.0, got %.4f", result.Multiplier)
	}
}
