package pricing

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	// pricing:surge:<region> → float64 multiplier, 60s TTL
	surgeCacheKeyF = "pricing:surge:%s"
	// region:drivers:<region> → SET of online driver IDs
	regionDriversKeyF = "region:drivers:%s"
	// region:requests:<region> → ZSET of request IDs scored by unix timestamp
	regionRequestsKeyF = "region:requests:%s"
	// surge cache TTL per docs/pricing-service.md
	surgeCacheTTL = 60 * time.Second
	// demand window: 5 minutes, per docs/pricing-service.md
	demandWindowSec = 300
)

// RedisRepository provides the Redis operations needed by the Pricing Service,
// per docs/pricing-service.md's Redis Integration section.
type RedisRepository struct {
	client *redis.Client
}

// NewRedisRepository returns a RedisRepository backed by the given client.
func NewRedisRepository(client *redis.Client) *RedisRepository {
	return &RedisRepository{client: client}
}

// GetCachedMultiplier reads a cached surge multiplier from Redis.
// Returns (0, false, nil) on cache miss.
func (r *RedisRepository) GetCachedMultiplier(ctx context.Context, regionID string) (float64, bool, error) {
	val, err := r.client.Get(ctx, fmt.Sprintf(surgeCacheKeyF, regionID)).Result()
	if err == redis.Nil {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("redis GET surge %s: %w", regionID, err)
	}
	m, err := strconv.ParseFloat(val, 64)
	if err != nil {
		return 0, false, fmt.Errorf("parse multiplier %q: %w", val, err)
	}
	return m, true, nil
}

// SetCachedMultiplier writes a surge multiplier with 60s TTL.
func (r *RedisRepository) SetCachedMultiplier(ctx context.Context, regionID string, multiplier float64) error {
	return r.client.Set(ctx, fmt.Sprintf(surgeCacheKeyF, regionID), strconv.FormatFloat(multiplier, 'f', 4, 64), surgeCacheTTL).Err()
}

// GetDriverCount returns the number of drivers in the region set.
func (r *RedisRepository) GetDriverCount(ctx context.Context, regionID string) (int, error) {
	n, err := r.client.SCard(ctx, fmt.Sprintf(regionDriversKeyF, regionID)).Result()
	if err != nil {
		return 0, fmt.Errorf("scard region:drivers:%s: %w", regionID, err)
	}
	return int(n), nil
}

// RecordRideRequest appends a ride request to the rolling 5-minute ZSET.
func (r *RedisRepository) RecordRideRequest(ctx context.Context, regionID, requestID string) error {
	now := float64(time.Now().Unix())
	key := fmt.Sprintf(regionRequestsKeyF, regionID)
	return r.client.ZAdd(ctx, key, redis.Z{Score: now, Member: requestID}).Err()
}

// GetRequestCount trims old entries and returns the count within the last 5 minutes.
func (r *RedisRepository) GetRequestCount(ctx context.Context, regionID string) (int, error) {
	key := fmt.Sprintf(regionRequestsKeyF, regionID)
	cutoff := float64(time.Now().Unix() - demandWindowSec)
	// Trim entries older than 5 minutes
	if err := r.client.ZRemRangeByScore(ctx, key, "0", strconv.FormatFloat(cutoff, 'f', 0, 64)).Err(); err != nil {
		return 0, fmt.Errorf("zremrangebyscore: %w", err)
	}
	n, err := r.client.ZCard(ctx, key).Result()
	if err != nil {
		return 0, fmt.Errorf("zcard: %w", err)
	}
	return int(n), nil
}

// AddDriverToRegion adds a driver to the region driver set.
func (r *RedisRepository) AddDriverToRegion(ctx context.Context, regionID, driverID string) error {
	return r.client.SAdd(ctx, fmt.Sprintf(regionDriversKeyF, regionID), driverID).Err()
}

// ActiveRegions returns all region IDs that have data in either the driver
// set or the request ZSET (via KEYS scan). In production this would use a
// maintained region set; KEYS is only safe on small data sets.
func (r *RedisRepository) ActiveRegions(ctx context.Context) ([]string, error) {
	seen := map[string]struct{}{}

	driverKeys, err := r.client.Keys(ctx, "region:drivers:*").Result()
	if err != nil {
		return nil, fmt.Errorf("keys region:drivers:*: %w", err)
	}
	for _, k := range driverKeys {
		seen[k[len("region:drivers:"):]] = struct{}{}
	}

	requestKeys, err := r.client.Keys(ctx, "region:requests:*").Result()
	if err != nil {
		return nil, fmt.Errorf("keys region:requests:*: %w", err)
	}
	for _, k := range requestKeys {
		seen[k[len("region:requests:"):]] = struct{}{}
	}

	regions := make([]string, 0, len(seen))
	for r := range seen {
		regions = append(regions, r)
	}
	return regions, nil
}
