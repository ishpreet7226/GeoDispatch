package rider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrRideRequestNotFound is returned when a ride request record does not exist.
var ErrRideRequestNotFound = errors.New("ride request not found")

// ErrNotCancellable is returned when a ride request is not in a cancellable
// status (pending or matched).
var ErrNotCancellable = errors.New("ride request cannot be cancelled in its current status")

// RideRequestRepository persists and retrieves ride requests.
type RideRequestRepository interface {
	Create(ctx context.Context, rr RideRequest) (RideRequest, error)
	GetByID(ctx context.Context, id string) (RideRequest, error)
	GetActivePendingForRider(ctx context.Context, riderID string) (RideRequest, error)
	UpdateStatus(ctx context.Context, id, status string, metadata map[string]any) (RideRequest, error)
	CancelIfCancellable(ctx context.Context, id string) (RideRequest, error)
}

const rideRequestColumns = `id, rider_id, status, pickup_lat, pickup_lng, dropoff_lat, dropoff_lng, vehicle_type, surge_multiplier, requested_at, metadata::text`

// PostgresRideRequestRepository implements RideRequestRepository using pgxpool.
type PostgresRideRequestRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresRideRequestRepository returns a PostgresRideRequestRepository
// backed by the given pool.
func NewPostgresRideRequestRepository(pool *pgxpool.Pool) *PostgresRideRequestRepository {
	return &PostgresRideRequestRepository{pool: pool}
}

func (r *PostgresRideRequestRepository) Create(ctx context.Context, rr RideRequest) (RideRequest, error) {
	const q = `
		INSERT INTO ride_requests (rider_id, status, pickup_lat, pickup_lng, dropoff_lat, dropoff_lng, vehicle_type, surge_multiplier, expires_at)
		VALUES ($1, 'pending', $2, $3, $4, $5, $6, $7, NOW() + INTERVAL '2 minutes')
		RETURNING ` + rideRequestColumns

	row := r.pool.QueryRow(ctx, q,
		rr.RiderID, rr.PickupLat, rr.PickupLng, rr.DropoffLat, rr.DropoffLng, rr.VehicleType, rr.SurgeMultiplier,
	)
	out, err := scanRideRequest(row)
	if err != nil && isUniqueViolation(err) {
		return RideRequest{}, ErrActiveRequestExists
	}
	return out, err
}

func (r *PostgresRideRequestRepository) GetByID(ctx context.Context, id string) (RideRequest, error) {
	if _, err := r.pool.Exec(ctx, `UPDATE ride_requests SET status = 'unmatched'
		WHERE id = $1 AND status = 'pending' AND expires_at <= NOW()`, id); err != nil {
		return RideRequest{}, err
	}
	const q = `SELECT ` + rideRequestColumns + ` FROM ride_requests WHERE id = $1`
	out, err := scanRideRequest(r.pool.QueryRow(ctx, q, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return RideRequest{}, ErrRideRequestNotFound
	}
	return out, err
}

func (r *PostgresRideRequestRepository) GetActivePendingForRider(ctx context.Context, riderID string) (RideRequest, error) {
	if _, err := r.pool.Exec(ctx, `UPDATE ride_requests SET status = 'unmatched'
		WHERE rider_id = $1 AND status = 'pending' AND expires_at <= NOW()`, riderID); err != nil {
		return RideRequest{}, err
	}
	const q = `SELECT ` + rideRequestColumns + ` FROM ride_requests WHERE rider_id = $1 AND status IN ('pending','matched') ORDER BY requested_at DESC LIMIT 1`
	out, err := scanRideRequest(r.pool.QueryRow(ctx, q, riderID))
	if errors.Is(err, pgx.ErrNoRows) {
		return RideRequest{}, ErrRideRequestNotFound
	}
	return out, err
}

// UpdateStatus merges the ETA without overwriting a newer trip transition.
func (r *PostgresRideRequestRepository) UpdateStatus(ctx context.Context, id, status string, metadata map[string]any) (RideRequest, error) {
	var metadataText *string
	if metadata != nil {
		b, err := json.Marshal(metadata)
		if err != nil {
			return RideRequest{}, fmt.Errorf("marshal metadata: %w", err)
		}
		s := string(b)
		metadataText = &s
	}

	const q = `
		UPDATE ride_requests
		SET status = $1, metadata = COALESCE($2::jsonb, '{}'::jsonb) || metadata
		WHERE id = $3 AND (status = 'pending' OR (status = 'matched' AND $1 = 'matched'))
		RETURNING ` + rideRequestColumns

	out, err := scanRideRequest(r.pool.QueryRow(ctx, q, status, metadataText, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return RideRequest{}, ErrRideRequestNotFound
	}
	return out, err
}

func (r *PostgresRideRequestRepository) CancelIfCancellable(ctx context.Context, id string) (RideRequest, error) {
	// The trip trigger synchronizes the request in the same transaction.
	// Only a still-pending request can be cancelled without a trip.
	const q = `UPDATE ride_requests SET status = 'cancelled'
		WHERE id = $1 AND status = 'pending' RETURNING ` + rideRequestColumns
	out, err := scanRideRequest(r.pool.QueryRow(ctx, q, id))
	if !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	tag, err := r.pool.Exec(ctx, `UPDATE trips SET status = 'cancelled',
		cancelled_at = NOW(), cancel_reason = 'Rider cancelled', version = version + 1
		WHERE ride_request_id = $1 AND status = 'accepted'`, id)
	if err != nil {
		return RideRequest{}, err
	}
	if tag.RowsAffected() == 0 {
		return RideRequest{}, ErrNotCancellable
	}
	return r.GetByID(ctx, id)
}

func scanRideRequest(row pgx.Row) (RideRequest, error) {
	var out RideRequest
	var metadataText *string
	err := row.Scan(
		&out.ID, &out.RiderID, &out.Status,
		&out.PickupLat, &out.PickupLng, &out.DropoffLat, &out.DropoffLng,
		&out.VehicleType, &out.SurgeMultiplier, &out.RequestedAt, &metadataText,
	)
	if err != nil {
		return RideRequest{}, err
	}
	if metadataText != nil && *metadataText != "" {
		if err := json.Unmarshal([]byte(*metadataText), &out.Metadata); err != nil {
			return RideRequest{}, fmt.Errorf("unmarshal metadata: %w", err)
		}
	}
	return out, nil
}
