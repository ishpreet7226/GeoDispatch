package pricing

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/yourorg/geodispatch/pkg/events"
	"github.com/yourorg/geodispatch/pkg/kafka"
)

const (
	// updateInterval is how often the background cycle recomputes surge
	// for all active regions, per docs/pricing-service.md.
	updateInterval = 30 * time.Second

	// significantDelta is the minimum change in multiplier that triggers
	// a pricing.updated Kafka event, per docs/pricing-service.md.
	significantDelta = 0.2

	// fallbackMaxAge is how long the in-memory cache is considered valid
	// when Redis is unreachable, per docs/pricing-service.md Failure Scenarios.
	fallbackMaxAge = 5 * time.Minute

	defaultMultiplier = 1.0
)

// EventPublisher can publish a Kafka envelope.
type EventPublisher interface {
	Publish(ctx context.Context, key string, env kafka.Envelope) error
}

// Service orchestrates surge computation, caching, and Kafka integration.
type Service struct {
	redis   *RedisRepository
	pg      *PGRepository
	pub     EventPublisher
	metrics *Metrics
	log     *slog.Logger

	// In-memory fallback cache when Redis is unavailable.
	mu       sync.RWMutex
	fallback map[string]fallbackEntry
}

type fallbackEntry struct {
	multiplier float64
	computedAt time.Time
}

// NewService constructs a Pricing Service.
func NewService(r *RedisRepository, pg *PGRepository, pub EventPublisher, m *Metrics, log *slog.Logger) *Service {
	return &Service{
		redis:    r,
		pg:       pg,
		pub:      pub,
		metrics:  m,
		log:      log,
		fallback: make(map[string]fallbackEntry),
	}
}

// GetSurgeMultiplier returns the current surge multiplier for a region.
// It first checks the Redis cache; on cache miss it computes fresh and writes back.
// On Redis failure it falls back to the in-memory cache (up to 5 minutes stale).
func (s *Service) GetSurgeMultiplier(ctx context.Context, regionID string) SurgeResult {
	// Try Redis cache first.
	m, hit, err := s.redis.GetCachedMultiplier(ctx, regionID)
	if err != nil {
		s.log.Warn("redis get multiplier failed, using fallback", "region", regionID, "error", err)
		return s.fallbackResult(regionID)
	}
	if hit {
		s.metrics.redisCacheHit.Inc()
		return SurgeResult{
			RegionID:   regionID,
			Multiplier: m,
			ComputedAt: time.Now(),
			IsCached:   true,
		}
	}

	// Cache miss — compute fresh.
	s.metrics.redisCacheMiss.Inc()
	result := s.computeRegion(ctx, regionID)
	if err := s.redis.SetCachedMultiplier(ctx, regionID, result.Multiplier); err != nil {
		s.log.Warn("redis set multiplier failed", "region", regionID, "error", err)
	}
	return result
}

// computeRegion computes and returns surge for one region using live Redis data.
func (s *Service) computeRegion(ctx context.Context, regionID string) SurgeResult {
	driverCount, err := s.redis.GetDriverCount(ctx, regionID)
	if err != nil {
		s.log.Warn("get driver count failed", "region", regionID, "error", err)
	}
	requestCount, err := s.redis.GetRequestCount(ctx, regionID)
	if err != nil {
		s.log.Warn("get request count failed", "region", regionID, "error", err)
	}

	hour := time.Now().UTC().Hour()
	multiplier := ComputeSurge(driverCount, requestCount, hour)
	ratio := DemandRatio(driverCount, requestCount)

	s.setFallback(regionID, multiplier)

	return SurgeResult{
		RegionID:     regionID,
		Multiplier:   multiplier,
		DriverCount:  driverCount,
		RequestCount: requestCount,
		DemandRatio:  ratio,
		ComputedAt:   time.Now(),
	}
}

// RunUpdateCycle runs the background 30-second surge recomputation goroutine.
// It blocks until ctx is cancelled.
func (s *Service) RunUpdateCycle(ctx context.Context) {
	ticker := time.NewTicker(updateInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.updateAll(ctx)
		}
	}
}

func (s *Service) updateAll(ctx context.Context) {
	start := time.Now()

	regions, err := s.redis.ActiveRegions(ctx)
	if err != nil {
		s.log.Error("list active regions failed", "error", err)
		return
	}

	s.metrics.activeRegions.Set(float64(len(regions)))

	for _, regionID := range regions {
		prev, _, _ := s.redis.GetCachedMultiplier(ctx, regionID)
		result := s.computeRegion(ctx, regionID)

		if err := s.redis.SetCachedMultiplier(ctx, regionID, result.Multiplier); err != nil {
			s.log.Error("set cached multiplier failed", "region", regionID, "error", err)
		}
		s.metrics.surgeMultiplier.WithLabelValues(regionID).Set(result.Multiplier)

		// Persist history (non-fatal if PG is down).
		if s.pg != nil {
			if err := s.pg.InsertPricingHistory(ctx, pricingHistoryRow{
				RegionID:     regionID,
				Multiplier:   result.Multiplier,
				DriverCount:  result.DriverCount,
				RequestCount: result.RequestCount,
			}); err != nil {
				s.log.Warn("insert pricing_history failed", "region", regionID, "error", err)
			}
		}

		// Publish pricing.updated when multiplier changes significantly.
		if math.Abs(result.Multiplier-prev) >= significantDelta {
			s.publish(ctx, regionID, result.Multiplier)
		}
	}

	s.metrics.updateCycleDuration.Observe(time.Since(start).Seconds())
	s.log.Info("surge update cycle complete", "regions", len(regions), "duration_ms", time.Since(start).Milliseconds())
}

func (s *Service) publish(ctx context.Context, regionID string, multiplier float64) {
	if s.pub == nil {
		return
	}
	env, err := kafka.NewEnvelope(events.TopicPricingUpdated, "", events.PricingUpdatedPayload{
		RegionID:        regionID,
		SurgeMultiplier: multiplier,
	})
	if err != nil {
		s.log.Error("build pricing.updated envelope", "error", err)
		return
	}
	if err := s.pub.Publish(ctx, regionID, env); err != nil {
		s.log.Error("publish pricing.updated failed", "region", regionID, "error", err)
	}
}

// HandleRideRequested processes a ride.requested Kafka event: records the
// request in the rolling 5-min demand window.
func (s *Service) HandleRideRequested(ctx context.Context, env kafka.Envelope) error {
	var p events.RideRequestedPayload
	if err := json.Unmarshal(env.Payload, &p); err != nil {
		return fmt.Errorf("decode ride.requested: %w", err)
	}
	regionID := p.RegionID
	if regionID == "" {
		regionID = "default"
	}
	return s.redis.RecordRideRequest(ctx, regionID, p.RideRequestID)
}

// HandleDriverLocation processes a driver.location_updated Kafka event:
// adds the driver to the region driver set.
func (s *Service) HandleDriverLocation(ctx context.Context, env kafka.Envelope) error {
	var p events.DriverLocationUpdatedPayload
	if err := json.Unmarshal(env.Payload, &p); err != nil {
		return fmt.Errorf("decode driver.location_updated: %w", err)
	}
	// Compute geohash-5 region from lat/lng (simplified: use "default" if not set)
	// In production this would call pkg/geo.RegionFromLatLng(p.Lat, p.Lng).
	regionID := "default"
	return s.redis.AddDriverToRegion(ctx, regionID, p.DriverID)
}

// ConsumeEnvelope is a kafka.HandlerFunc that dispatches pricing-relevant events.
func (s *Service) ConsumeEnvelope(ctx context.Context, env kafka.Envelope) error {
	switch env.EventType {
	case events.TopicRideRequested:
		return s.HandleRideRequested(ctx, env)
	case events.TopicDriverLocationUpdate:
		return s.HandleDriverLocation(ctx, env)
	default:
		return nil
	}
}

// fallbackResult returns the in-memory cached value for regionID, or 1.0 if
// the fallback is older than fallbackMaxAge or not present.
func (s *Service) fallbackResult(regionID string) SurgeResult {
	s.mu.RLock()
	entry, ok := s.fallback[regionID]
	s.mu.RUnlock()

	if ok && time.Since(entry.computedAt) < fallbackMaxAge {
		return SurgeResult{
			RegionID:   regionID,
			Multiplier: entry.multiplier,
			ComputedAt: entry.computedAt,
			IsCached:   true,
		}
	}
	return SurgeResult{RegionID: regionID, Multiplier: defaultMultiplier, ComputedAt: time.Now()}
}

func (s *Service) setFallback(regionID string, multiplier float64) {
	s.mu.Lock()
	s.fallback[regionID] = fallbackEntry{multiplier: multiplier, computedAt: time.Now()}
	s.mu.Unlock()
}
