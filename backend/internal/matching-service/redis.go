package matching

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	geoIndexKey          = "drivers:geo"
	driverHashKeyF       = "driver:%s"
	driverLockKeyF       = "driver:%s:lock"
	staleHeartbeatWindow = 30 * time.Second
)

// GeoLockRepository maintains the Redis-backed geospatial driver search and
// the distributed per-driver reservation lock described in
// docs/matching-service.md.
type GeoLockRepository interface {
	// FindCandidates returns up to count online, non-stale drivers within
	// radiusKm of (lat, lng), nearest first.
	FindCandidates(ctx context.Context, lat, lng, radiusKm float64, count int) ([]Candidate, error)
	// TryReserve atomically acquires the per-driver lock via SET NX EX. It
	// returns false (no error) if the lock is already held.
	TryReserve(ctx context.Context, driverID, rideRequestID string, ttl time.Duration) (bool, error)
	// MarkReserved flags a driver as reserved for the given trip in its
	// metadata hash.
	MarkReserved(ctx context.Context, driverID, tripID string) error
	// ReleaseReservation returns a driver to the online pool and clears its
	// lock, used to roll back a reservation when trip creation fails.
	ReleaseReservation(ctx context.Context, driverID, rideRequestID string) error
}

// RedisGeoLockRepository implements GeoLockRepository using Redis GEO
// commands, hashes, and SET NX EX, per docs/redis.md and
// docs/matching-service.md.
type RedisGeoLockRepository struct {
	client *redis.Client
}

// NewRedisGeoLockRepository returns a RedisGeoLockRepository backed by the
// given client.
func NewRedisGeoLockRepository(client *redis.Client) *RedisGeoLockRepository {
	return &RedisGeoLockRepository{client: client}
}

// FindCandidates implements the GEORADIUS + HGETALL filtering step of the
// matching algorithm: candidates must be status "online" with a heartbeat
// no older than staleHeartbeatWindow.
func (r *RedisGeoLockRepository) FindCandidates(ctx context.Context, lat, lng, radiusKm float64, count int) ([]Candidate, error) {
	//nolint:staticcheck // GEORADIUS matches docs/matching-service.md and is required for miniredis-backed tests.
	locations, err := r.client.GeoRadius(ctx, geoIndexKey, lng, lat, &redis.GeoRadiusQuery{
		Radius:   radiusKm,
		Unit:     "km",
		WithDist: true,
		Sort:     "ASC",
		Count:    count,
	}).Result()
	if err != nil {
		return nil, fmt.Errorf("georadius: %w", err)
	}

	now := time.Now()
	candidates := make([]Candidate, 0, len(locations))
	for _, loc := range locations {
		meta, err := r.client.HGetAll(ctx, driverHashKey(loc.Name)).Result()
		if err != nil {
			return nil, fmt.Errorf("hgetall %s: %w", loc.Name, err)
		}
		if len(meta) == 0 {
			// Hash expired (heartbeat timed out) — implicitly offline.
			continue
		}
		if meta["status"] != "online" || meta["trip_id"] != "" {
			continue
		}
		lastSeen, err := strconv.ParseInt(meta["last_seen"], 10, 64)
		if err != nil || now.Sub(time.Unix(lastSeen, 0)) > staleHeartbeatWindow {
			continue
		}
		candidates = append(candidates, Candidate{DriverID: loc.Name, DistanceKM: loc.Dist, Vehicle: meta["vehicle"]})
	}
	return candidates, nil
}

// TryReserve implements the atomic SET NX EX distributed lock that prevents
// double-booking a driver across concurrent matchers.
func (r *RedisGeoLockRepository) TryReserve(ctx context.Context, driverID, rideRequestID string, ttl time.Duration) (bool, error) {
	ok, err := r.client.SetNX(ctx, driverLockKey(driverID), rideRequestID, ttl).Result()
	if err != nil {
		return false, fmt.Errorf("setnx lock: %w", err)
	}
	return ok, nil
}

// MarkReserved records the reservation on the driver's metadata hash.
func (r *RedisGeoLockRepository) MarkReserved(ctx context.Context, driverID, tripID string) error {
	const reserve = `
		if redis.call('get',KEYS[1]) ~= ARGV[1] then return 0 end
		local status = redis.call('hget',KEYS[2],'status')
		if status and status ~= 'online' then return 0 end
		redis.call('hset',KEYS[2],'status','reserved','trip_id',ARGV[1])
		return 1`
	ok, err := r.client.Eval(ctx, reserve, []string{driverLockKey(driverID), driverHashKey(driverID)}, tripID).Int()
	if err != nil {
		return fmt.Errorf("reserve: %w", err)
	}
	if ok != 1 {
		return fmt.Errorf("reservation expired or driver unavailable")
	}
	return nil
}

// ReleaseReservation returns a driver to the online pool and deletes its
// lock immediately, rather than waiting out the lock TTL, so a downstream
// failure (e.g. trip creation) does not needlessly strand the driver.
func (r *RedisGeoLockRepository) ReleaseReservation(ctx context.Context, driverID, rideRequestID string) error {
	const release = `
		if redis.call('get',KEYS[1]) ~= ARGV[1] then return 0 end
		if redis.call('hget',KEYS[2],'trip_id') == ARGV[1] then
			redis.call('hset',KEYS[2],'status','online','trip_id','')
		end
		return redis.call('del',KEYS[1])`
	return r.client.Eval(ctx, release, []string{driverLockKey(driverID), driverHashKey(driverID)}, rideRequestID).Err()
}

func driverHashKey(driverID string) string {
	return fmt.Sprintf(driverHashKeyF, driverID)
}

func driverLockKey(driverID string) string {
	return fmt.Sprintf(driverLockKeyF, driverID)
}
