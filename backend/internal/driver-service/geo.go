package driver

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	geoIndexKey    = "drivers:geo"
	driverHashTTL  = 60 * time.Second
	driverHashKeyF = "driver:%s"
)

// LocationUpdate is a single driver GPS report.
type LocationUpdate struct {
	DriverID  string
	Lat       float64
	Lng       float64
	Heading   int
	SpeedKMH  float64
	Vehicle   string
	Timestamp time.Time
}

// NearbyDriver is a candidate returned by a geospatial search, enriched with
// its current status from the driver metadata hash.
type NearbyDriver struct {
	DriverID   string
	Lat        float64
	Lng        float64
	DistanceKM float64
	Status     string
}

// GeoRepository maintains the Redis-backed geospatial driver index and
// per-driver ephemeral state.
type GeoRepository interface {
	UpdateLocation(ctx context.Context, u LocationUpdate) error
	SetStatus(ctx context.Context, driverID, status string) error
	RemoveDriver(ctx context.Context, driverID string) error
	Nearby(ctx context.Context, lat, lng, radiusKm float64, count int) ([]NearbyDriver, error)
}

// RedisGeoRepository implements GeoRepository using Redis GEO commands and
// hashes, per docs/redis.md.
type RedisGeoRepository struct {
	client *redis.Client
	// A request id in Redis is a hint. PostgreSQL decides when it can be released.
	ReservationActive func(context.Context, string) (bool, error)
}

// NewRedisGeoRepository returns a RedisGeoRepository backed by the given
// client.
func NewRedisGeoRepository(client *redis.Client) *RedisGeoRepository {
	return &RedisGeoRepository{client: client}
}

// UpdateLocation performs GEOADD + HSET + EXPIRE for a driver heartbeat.
func (r *RedisGeoRepository) UpdateLocation(ctx context.Context, u LocationUpdate) error {
	if err := r.client.GeoAdd(ctx, geoIndexKey, &redis.GeoLocation{
		Name:      u.DriverID,
		Longitude: u.Lng,
		Latitude:  u.Lat,
	}).Err(); err != nil {
		return fmt.Errorf("geoadd: %w", err)
	}

	key := hashKey(u.DriverID)
	fields := map[string]any{
		"lat":       strconv.FormatFloat(u.Lat, 'f', -1, 64),
		"lng":       strconv.FormatFloat(u.Lng, 'f', -1, 64),
		"last_seen": strconv.FormatInt(u.Timestamp.Unix(), 10),
	}
	if u.Vehicle != "" {
		fields["vehicle"] = u.Vehicle
	}
	if err := r.client.HSet(ctx, key, fields).Err(); err != nil {
		return fmt.Errorf("hset: %w", err)
	}
	if err := r.client.HSetNX(ctx, key, "status", "online").Err(); err != nil {
		return fmt.Errorf("initialize status: %w", err)
	}
	if err := r.client.Expire(ctx, key, driverHashTTL).Err(); err != nil {
		return fmt.Errorf("expire: %w", err)
	}
	if r.ReservationActive == nil {
		return nil
	}
	requestID, err := r.client.HGet(ctx, key, "trip_id").Result()
	if err == redis.Nil || (err == nil && requestID == "") {
		return nil
	}
	if err != nil {
		return err
	}
	active, err := r.ReservationActive(ctx, requestID)
	if err != nil || active {
		return err
	}
	// Compare the owner again in Redis so a late heartbeat cannot clear a newer booking.
	const clear = `
		if redis.call('hget',KEYS[1],'trip_id') ~= ARGV[1] then return 0 end
		redis.call('hdel',KEYS[1],'trip_id')
		if redis.call('hget',KEYS[1],'status') == 'reserved' then
			redis.call('hset',KEYS[1],'status','online')
		end
		if redis.call('get',KEYS[2]) == ARGV[1] then redis.call('del',KEYS[2]) end
		return 1`
	return r.client.Eval(ctx, clear, []string{key, key + ":lock"}, requestID).Err()
}

// SetStatus updates only the status field of a driver's metadata hash.
func (r *RedisGeoRepository) SetStatus(ctx context.Context, driverID, status string) error {
	return r.client.HSet(ctx, hashKey(driverID), "status", status).Err()
}

// RemoveDriver removes a driver from the GEO index and deletes its metadata
// hash. Called on clean disconnect or explicit offline toggle.
func (r *RedisGeoRepository) RemoveDriver(ctx context.Context, driverID string) error {
	if err := r.client.ZRem(ctx, geoIndexKey, driverID).Err(); err != nil {
		return fmt.Errorf("zrem: %w", err)
	}
	if err := r.client.Del(ctx, hashKey(driverID)).Err(); err != nil {
		return fmt.Errorf("del: %w", err)
	}
	return nil
}

// Nearby returns up to count online drivers within radiusKm of (lat, lng),
// sorted by ascending distance. Implemented with GEORADIUS (per
// docs/matching-service.md's search algorithm) rather than GEOSEARCH for
// broader Redis-version compatibility.
func (r *RedisGeoRepository) Nearby(ctx context.Context, lat, lng, radiusKm float64, count int) ([]NearbyDriver, error) {
	//nolint:staticcheck // GEORADIUS matches docs/matching-service.md and is required for miniredis-backed tests.
	locations, err := r.client.GeoRadius(ctx, geoIndexKey, lng, lat, &redis.GeoRadiusQuery{
		Radius:    radiusKm,
		Unit:      "km",
		WithCoord: true,
		WithDist:  true,
		Sort:      "ASC",
		Count:     count,
	}).Result()
	if err != nil {
		return nil, fmt.Errorf("georadius: %w", err)
	}

	results := make([]NearbyDriver, 0, len(locations))
	for _, loc := range locations {
		status, err := r.client.HGet(ctx, hashKey(loc.Name), "status").Result()
		if err != nil {
			if err == redis.Nil {
				// Hash expired (heartbeat timed out) — implicitly offline.
				continue
			}
			return nil, fmt.Errorf("hget status for %s: %w", loc.Name, err)
		}
		if status != "online" {
			continue
		}
		results = append(results, NearbyDriver{
			DriverID:   loc.Name,
			Lat:        loc.Latitude,
			Lng:        loc.Longitude,
			DistanceKM: loc.Dist,
			Status:     status,
		})
	}
	return results, nil
}

func hashKey(driverID string) string {
	return fmt.Sprintf(driverHashKeyF, driverID)
}
