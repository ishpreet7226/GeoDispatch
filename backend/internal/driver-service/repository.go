package driver

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound is returned when a driver record does not exist.
var ErrNotFound = errors.New("driver not found")

// ErrDuplicateEmail is returned when registering with an email already in use.
var ErrDuplicateEmail = errors.New("email already registered")

// Repository persists and retrieves driver records.
type Repository interface {
	Create(ctx context.Context, d Driver) (Driver, error)
	GetByEmail(ctx context.Context, email string) (Driver, error)
	GetByID(ctx context.Context, id string) (Driver, error)
	UpdateStatus(ctx context.Context, id, status string) error
}

// PostgresRepository implements Repository using pgxpool.
type PostgresRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresRepository returns a PostgresRepository backed by the given pool.
func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

func (r *PostgresRepository) Create(ctx context.Context, d Driver) (Driver, error) {
	const q = `
		INSERT INTO drivers (name, email, password_hash, phone, vehicle_type)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, name, email, password_hash, phone, vehicle_type, status, created_at, updated_at`

	var out Driver
	err := r.pool.QueryRow(ctx, q, d.Name, d.Email, d.PasswordHash, d.Phone, d.VehicleType).Scan(
		&out.ID, &out.Name, &out.Email, &out.PasswordHash, &out.Phone, &out.VehicleType, &out.Status,
		&out.CreatedAt, &out.UpdatedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return Driver{}, ErrDuplicateEmail
		}
		return Driver{}, err
	}
	return out, nil
}

func (r *PostgresRepository) GetByEmail(ctx context.Context, email string) (Driver, error) {
	const q = `
		SELECT id, name, email, password_hash, phone, vehicle_type, status, created_at, updated_at
		FROM drivers WHERE email = $1`

	var out Driver
	err := r.pool.QueryRow(ctx, q, email).Scan(
		&out.ID, &out.Name, &out.Email, &out.PasswordHash, &out.Phone, &out.VehicleType, &out.Status,
		&out.CreatedAt, &out.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Driver{}, ErrNotFound
	}
	if err != nil {
		return Driver{}, err
	}
	return out, nil
}

func (r *PostgresRepository) GetByID(ctx context.Context, id string) (Driver, error) {
	const q = `
		SELECT id, name, email, password_hash, phone, vehicle_type, status, created_at, updated_at
		FROM drivers WHERE id = $1`

	var out Driver
	err := r.pool.QueryRow(ctx, q, id).Scan(
		&out.ID, &out.Name, &out.Email, &out.PasswordHash, &out.Phone, &out.VehicleType, &out.Status,
		&out.CreatedAt, &out.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Driver{}, ErrNotFound
	}
	if err != nil {
		return Driver{}, err
	}
	return out, nil
}

func (r *PostgresRepository) UpdateStatus(ctx context.Context, id, status string) error {
	const q = `UPDATE drivers SET status = $1, updated_at = $2 WHERE id = $3`
	tag, err := r.pool.Exec(ctx, q, status, time.Now(), id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func isUniqueViolation(err error) bool {
	var pgErr interface{ SQLState() string }
	if errors.As(err, &pgErr) {
		return pgErr.SQLState() == "23505"
	}
	return false
}
