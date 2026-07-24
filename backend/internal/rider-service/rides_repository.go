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
		INSERT INTO ride_requests (rider_id, status, pickup_lat, pickup_lng, dropoff_lat, dropoff_lng, vehicle_type, surge_multiplier)
		VALUES ($1, 'pending', $2, $3, $4, $5, $6, $7)
		RETURNING ` + rideRequestColumns

	row := r.pool.QueryRow(ctx, q,
		rr.RiderID, rr.PickupLat, rr.PickupLng, rr.DropoffLat, rr.DropoffLng, rr.VehicleType, rr.SurgeMultiplier,
	)
	return scanRideRequest(row)
}

func (r *PostgresRideRequestRepository) GetByID(ctx context.Context, id string) (RideRequest, error) {
	const q = `SELECT ` + rideRequestColumns + ` FROM ride_requests WHERE id = $1`
	out, err := scanRideRequest(r.pool.QueryRow(ctx, q, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return RideRequest{}, ErrRideRequestNotFound
	}
	return out, err
}

func (r *PostgresRideRequestRepository) GetActivePendingForRider(ctx context.Context, riderID string) (RideRequest, error) {
	const q = `SELECT ` + rideRequestColumns + ` FROM ride_requests WHERE rider_id = $1 AND status = 'pending' ORDER BY requested_at DESC LIMIT 1`
	out, err := scanRideRequest(r.pool.QueryRow(ctx, q, riderID))
	if errors.Is(err, pgx.ErrNoRows) {
		return RideRequest{}, ErrRideRequestNotFound
	}
	return out, err
}

// UpdateStatus sets the status and, if metadata is non-nil, replaces the
// stored metadata (used to record the match outcome).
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
		SET status = $1, metadata = COALESCE($2::jsonb, metadata)
		WHERE id = $3
		RETURNING ` + rideRequestColumns

	out, err := scanRideRequest(r.pool.QueryRow(ctx, q, status, metadataText, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return RideRequest{}, ErrRideRequestNotFound
	}
	return out, err
}

func (r *PostgresRideRequestRepository) CancelIfCancellable(ctx context.Context, id string) (RideRequest, error) {
	const q = `
		UPDATE ride_requests
		SET status = 'cancelled'
		WHERE id = $1 AND status IN ('pending', 'matched')
		RETURNING ` + rideRequestColumns

	out, err := scanRideRequest(r.pool.QueryRow(ctx, q, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return RideRequest{}, ErrNotCancellable
	}
	return out, err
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
