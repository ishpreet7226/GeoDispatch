package trip

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound is returned when a trip record does not exist.
var ErrNotFound = errors.New("trip not found")

// ErrConflict is returned when an optimistic-locked update matches no rows,
// meaning the trip was concurrently modified (or is not in the expected
// status) since it was last read.
var ErrConflict = errors.New("trip was modified concurrently")

// StatusUpdate describes an optimistically-locked trip status transition.
type StatusUpdate struct {
	ID             string
	CurrentStatus  string
	NewStatus      string
	CurrentVersion int
	CancelReason   string
	FinalFare      *float64
}

// Repository persists and retrieves trip records.
type Repository interface {
	// Create inserts a trip for a ride request. Idempotent: if a trip for
	// ride_request_id already exists (ON CONFLICT DO NOTHING, per
	// docs/trip-service.md), the existing trip is returned instead of an
	// error, so replays of a create call are safe.
	Create(ctx context.Context, req CreateTripRequest) (Trip, error)
	GetByID(ctx context.Context, id string) (Trip, error)
	UpdateStatus(ctx context.Context, u StatusUpdate) (Trip, error)
	ListForUser(ctx context.Context, userID, role, status string, limit, offset int) ([]Trip, int, error)
}

const tripColumns = `id, ride_request_id, rider_id, driver_id, status, pickup_lat, pickup_lng, dropoff_lat, dropoff_lng,
	surge_multiplier, base_fare, final_fare, version, requested_at, accepted_at, started_at, completed_at,
	cancelled_at, cancel_reason`

// PostgresRepository implements Repository using pgxpool.
type PostgresRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresRepository returns a PostgresRepository backed by the given pool.
func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

func (r *PostgresRepository) Create(ctx context.Context, req CreateTripRequest) (Trip, error) {
	q := `
		INSERT INTO trips (ride_request_id, rider_id, driver_id, status, pickup_lat, pickup_lng, dropoff_lat, dropoff_lng, surge_multiplier, requested_at, accepted_at)
		VALUES ($1, $2, $3, 'accepted', $4, $5, $6, $7, $8, NOW(), NOW())
		ON CONFLICT (ride_request_id) DO NOTHING
		RETURNING ` + tripColumns

	row := r.pool.QueryRow(ctx, q,
		req.RideRequestID, req.RiderID, req.DriverID,
		req.PickupLat, req.PickupLng, req.DropoffLat, req.DropoffLng,
		req.SurgeMultiplier,
	)
	out, err := scanTrip(row)
	if errors.Is(err, pgx.ErrNoRows) {
		// A trip for this ride request already exists (idempotent replay).
		return r.getByRideRequestID(ctx, req.RideRequestID)
	}
	if err != nil {
		return Trip{}, err
	}
	return out, nil
}

func (r *PostgresRepository) getByRideRequestID(ctx context.Context, rideRequestID string) (Trip, error) {
	q := `SELECT ` + tripColumns + ` FROM trips WHERE ride_request_id = $1`
	out, err := scanTrip(r.pool.QueryRow(ctx, q, rideRequestID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Trip{}, ErrNotFound
	}
	if err != nil {
		return Trip{}, err
	}
	return out, nil
}

func (r *PostgresRepository) GetByID(ctx context.Context, id string) (Trip, error) {
	q := `SELECT ` + tripColumns + ` FROM trips WHERE id = $1`
	out, err := scanTrip(r.pool.QueryRow(ctx, q, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Trip{}, ErrNotFound
	}
	if err != nil {
		return Trip{}, err
	}
	return out, nil
}

// UpdateStatus applies an optimistically-locked state transition, per the
// pattern in docs/trip-service.md: the WHERE clause pins both the expected
// version and the expected current status, so a concurrent transition (or a
// stale read) makes this a no-op that the caller observes as ErrConflict.
func (r *PostgresRepository) UpdateStatus(ctx context.Context, u StatusUpdate) (Trip, error) {
	var q string
	args := []any{u.NewStatus, u.ID, u.CurrentVersion, u.CurrentStatus}

	switch u.NewStatus {
	case "in_progress":
		q = `UPDATE trips SET status = $1, started_at = NOW(), version = version + 1
			WHERE id = $2 AND version = $3 AND status = $4
			RETURNING ` + tripColumns
	case "completed":
		q = `UPDATE trips SET status = $1, completed_at = NOW(), final_fare = $5, version = version + 1
			WHERE id = $2 AND version = $3 AND status = $4
			RETURNING ` + tripColumns
		args = append(args, u.FinalFare)
	case "cancelled":
		q = `UPDATE trips SET status = $1, cancelled_at = NOW(), cancel_reason = $5, version = version + 1
			WHERE id = $2 AND version = $3 AND status = $4
			RETURNING ` + tripColumns
		args = append(args, u.CancelReason)
	default:
		return Trip{}, fmt.Errorf("unsupported status transition to %q", u.NewStatus)
	}

	out, err := scanTrip(r.pool.QueryRow(ctx, q, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return Trip{}, ErrConflict
	}
	if err != nil {
		return Trip{}, err
	}
	return out, nil
}

// ListForUser returns a page of trips for the given user (scoped by role:
// "rider" filters on rider_id, anything else filters on driver_id),
// optionally filtered by status, most recent first.
func (r *PostgresRepository) ListForUser(ctx context.Context, userID, role, status string, limit, offset int) ([]Trip, int, error) {
	idCol := "driver_id"
	if role == "rider" {
		idCol = "rider_id"
	}

	countQ := fmt.Sprintf(`SELECT count(*) FROM trips WHERE %s = $1`, idCol)
	countArgs := []any{userID}
	listQ := fmt.Sprintf(`SELECT %s FROM trips WHERE %s = $1`, tripColumns, idCol)
	listArgs := []any{userID}

	if status != "" {
		countQ += ` AND status = $2`
		countArgs = append(countArgs, status)
		listQ += ` AND status = $2`
		listArgs = append(listArgs, status)
	}
	listQ += fmt.Sprintf(` ORDER BY requested_at DESC LIMIT $%d OFFSET $%d`, len(listArgs)+1, len(listArgs)+2)
	listArgs = append(listArgs, limit, offset)

	var total int
	if err := r.pool.QueryRow(ctx, countQ, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count trips: %w", err)
	}

	rows, err := r.pool.Query(ctx, listQ, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("list trips: %w", err)
	}
	defer rows.Close()

	var trips []Trip
	for rows.Next() {
		t, err := scanTripRow(rows)
		if err != nil {
			return nil, 0, err
		}
		trips = append(trips, t)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return trips, total, nil
}

// rowScanner is satisfied by both pgx.Row and pgx.Rows.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanTrip(row rowScanner) (Trip, error) {
	return scanTripRow(row)
}

func scanTripRow(row rowScanner) (Trip, error) {
	var t Trip
	err := row.Scan(
		&t.ID, &t.RideRequestID, &t.RiderID, &t.DriverID, &t.Status,
		&t.PickupLat, &t.PickupLng, &t.DropoffLat, &t.DropoffLng,
		&t.SurgeMultiplier, &t.BaseFare, &t.FinalFare, &t.Version,
		&t.RequestedAt, &t.AcceptedAt, &t.StartedAt, &t.CompletedAt,
		&t.CancelledAt, &t.CancelReason,
	)
	if err != nil {
		return Trip{}, err
	}
	return t, nil
}
