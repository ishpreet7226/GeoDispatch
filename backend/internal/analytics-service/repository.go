package analytics

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository persists aggregated analytics data to PostgreSQL, per
// docs/analytics-service.md's Data Model.
type Repository interface {
	ApplyTripMetricsDelta(ctx context.Context, d TripMetricsDelta) error
	RecordMatchStart(ctx context.Context, rideRequestID, regionID string, requestedAt time.Time) error
	// TakeMatchStart deletes and returns the pending match-start row for
	// rideRequestID, if any, so matching latency can be computed exactly
	// once per ride request.
	TakeMatchStart(ctx context.Context, rideRequestID string) (regionID string, requestedAt time.Time, ok bool, err error)
	RecordSurge(ctx context.Context, regionID string, multiplier float64, at time.Time) error
	RecordDemandRequest(ctx context.Context, regionID string, at time.Time) error
	RecordDemandDriverPing(ctx context.Context, regionID string, at time.Time) error

	Summary(ctx context.Context, since time.Time) (Summary, error)
	SurgeHistory(ctx context.Context, regionID string, since time.Time) ([]SurgeHistoryEntry, error)
	MatchingLatency(ctx context.Context, since time.Time) (MatchingLatency, error)
	TripVolume(ctx context.Context, since time.Time) ([]TripVolumePoint, error)
}

// PostgresRepository implements Repository over a pgxpool.Pool.
type PostgresRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresRepository constructs a PostgresRepository.
func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

// ApplyTripMetricsDelta upserts an incremental update into trip_metrics,
// idempotent by (window_start, region_id) per docs/kafka.md's at-least-once
// delivery guarantee for analytics consumers.
func (r *PostgresRepository) ApplyTripMetricsDelta(ctx context.Context, d TripMetricsDelta) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO trip_metrics (
			window_start, region_id, trips_requested, trips_matched,
			trips_completed, trips_cancelled, matching_ms_sum,
			matching_ms_count, fare_sum, fare_count
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (window_start, region_id) DO UPDATE SET
			trips_requested   = trip_metrics.trips_requested + EXCLUDED.trips_requested,
			trips_matched     = trip_metrics.trips_matched + EXCLUDED.trips_matched,
			trips_completed   = trip_metrics.trips_completed + EXCLUDED.trips_completed,
			trips_cancelled   = trip_metrics.trips_cancelled + EXCLUDED.trips_cancelled,
			matching_ms_sum   = trip_metrics.matching_ms_sum + EXCLUDED.matching_ms_sum,
			matching_ms_count = trip_metrics.matching_ms_count + EXCLUDED.matching_ms_count,
			fare_sum          = trip_metrics.fare_sum + EXCLUDED.fare_sum,
			fare_count        = trip_metrics.fare_count + EXCLUDED.fare_count
	`, d.WindowStart, d.RegionID, d.TripsRequested, d.TripsMatched, d.TripsCompleted,
		d.TripsCancelled, d.MatchingMsSum, d.MatchingMsCount, d.FareSum, d.FareCount)
	return err
}

// RecordMatchStart records a ride.requested timestamp, so a later
// driver.reserved event for the same ride_request_id can compute matching
// latency. A duplicate ride.requested redelivery is a no-op.
func (r *PostgresRepository) RecordMatchStart(ctx context.Context, rideRequestID, regionID string, requestedAt time.Time) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO pending_match_starts (ride_request_id, region_id, requested_at)
		VALUES ($1, $2, $3)
		ON CONFLICT (ride_request_id) DO NOTHING
	`, rideRequestID, regionID, requestedAt)
	return err
}

// TakeMatchStart atomically deletes and returns the pending match-start
// row, so a redelivered driver.reserved event does not double-count
// latency.
func (r *PostgresRepository) TakeMatchStart(ctx context.Context, rideRequestID string) (string, time.Time, bool, error) {
	var regionID string
	var requestedAt time.Time
	err := r.pool.QueryRow(ctx, `
		DELETE FROM pending_match_starts WHERE ride_request_id = $1
		RETURNING region_id, requested_at
	`, rideRequestID).Scan(&regionID, &requestedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", time.Time{}, false, nil
		}
		return "", time.Time{}, false, err
	}
	return regionID, requestedAt, true, nil
}

// RecordSurge appends a surge multiplier history entry.
func (r *PostgresRepository) RecordSurge(ctx context.Context, regionID string, multiplier float64, at time.Time) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO surge_history (region_id, surge_multiplier, recorded_at)
		VALUES ($1, $2, $3)
	`, regionID, multiplier, at)
	return err
}

// RecordDemandRequest increments the request_count of the demand snapshot
// bucket containing at.
func (r *PostgresRepository) RecordDemandRequest(ctx context.Context, regionID string, at time.Time) error {
	return r.upsertDemand(ctx, regionID, at, 1, 0)
}

// RecordDemandDriverPing increments the driver_count of the demand
// snapshot bucket containing at, from a sampled driver.location_updated
// event.
func (r *PostgresRepository) RecordDemandDriverPing(ctx context.Context, regionID string, at time.Time) error {
	return r.upsertDemand(ctx, regionID, at, 0, 1)
}

func (r *PostgresRepository) upsertDemand(ctx context.Context, regionID string, at time.Time, requestDelta, driverDelta int) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO demand_snapshots (region_id, driver_count, request_count, snapshot_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (region_id, snapshot_at) DO UPDATE SET
			driver_count  = demand_snapshots.driver_count + EXCLUDED.driver_count,
			request_count = demand_snapshots.request_count + EXCLUDED.request_count
	`, regionID, driverDelta, requestDelta, windowStart(at))
	return err
}

// Summary aggregates trip_metrics since the given time.
func (r *PostgresRepository) Summary(ctx context.Context, since time.Time) (Summary, error) {
	var s Summary
	var requested int
	err := r.pool.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(trips_requested), 0),
			COALESCE(SUM(trips_completed), 0),
			COALESCE(SUM(trips_cancelled), 0),
			COALESCE(SUM(matching_ms_sum) / NULLIF(SUM(matching_ms_count), 0), 0),
			COALESCE(SUM(fare_sum) / NULLIF(SUM(fare_count), 0), 0),
			COUNT(DISTINCT region_id)
		FROM trip_metrics
		WHERE window_start >= $1
	`, since).Scan(&requested, &s.TripsCompleted, &s.TripsCancelled, &s.AvgMatchingLatencyMS, &s.AvgFare, &s.ActiveRegions)
	if err != nil {
		return Summary{}, err
	}
	if requested > 0 {
		s.ConversionRate = float64(s.TripsCompleted) / float64(requested)
	}

	err = r.pool.QueryRow(ctx, `
		SELECT COALESCE(MAX(surge_multiplier), 0) FROM surge_history WHERE recorded_at >= $1
	`, since).Scan(&s.PeakSurgeMultiplier)
	if err != nil {
		return Summary{}, err
	}

	err = r.pool.QueryRow(ctx, `
		SELECT COALESCE(percentile_cont(0.99) WITHIN GROUP (ORDER BY matching_ms_sum / NULLIF(matching_ms_count, 0)), 0)
		FROM trip_metrics WHERE window_start >= $1 AND matching_ms_count > 0
	`, since).Scan(&s.P99MatchingLatencyMS)
	if err != nil {
		return Summary{}, err
	}

	s.Period = "last_24h"
	return s, nil
}

// SurgeHistory returns surge multiplier history for a region since the
// given time, most recent first.
func (r *PostgresRepository) SurgeHistory(ctx context.Context, regionID string, since time.Time) ([]SurgeHistoryEntry, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT recorded_at, surge_multiplier FROM surge_history
		WHERE region_id = $1 AND recorded_at >= $2
		ORDER BY recorded_at DESC
	`, regionID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []SurgeHistoryEntry
	for rows.Next() {
		var e SurgeHistoryEntry
		if err := rows.Scan(&e.RecordedAt, &e.SurgeMultiplier); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// MatchingLatency returns average and p95 matching latency across all
// regions since the given time.
func (r *PostgresRepository) MatchingLatency(ctx context.Context, since time.Time) (MatchingLatency, error) {
	var m MatchingLatency
	err := r.pool.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(matching_ms_sum) / NULLIF(SUM(matching_ms_count), 0), 0),
			COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY matching_ms_sum / NULLIF(matching_ms_count, 0)), 0)
		FROM trip_metrics WHERE window_start >= $1 AND matching_ms_count > 0
	`, since).Scan(&m.AvgMS, &m.P95MS)
	return m, err
}

// TripVolume returns per-window trip volume totals since the given time,
// oldest first.
func (r *PostgresRepository) TripVolume(ctx context.Context, since time.Time) ([]TripVolumePoint, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT window_start,
			SUM(trips_requested), SUM(trips_completed), SUM(trips_cancelled)
		FROM trip_metrics
		WHERE window_start >= $1
		GROUP BY window_start
		ORDER BY window_start ASC
	`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []TripVolumePoint
	for rows.Next() {
		var p TripVolumePoint
		if err := rows.Scan(&p.WindowStart, &p.TripsRequested, &p.TripsCompleted, &p.TripsCancelled); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
