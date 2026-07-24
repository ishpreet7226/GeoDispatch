package rider

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound is returned when a rider record does not exist.
var ErrNotFound = errors.New("rider not found")

// ErrDuplicateEmail is returned when registering with an email already in use.
var ErrDuplicateEmail = errors.New("email already registered")

// Repository persists and retrieves rider records.
type Repository interface {
	Create(ctx context.Context, r Rider) (Rider, error)
	GetByEmail(ctx context.Context, email string) (Rider, error)
	GetByID(ctx context.Context, id string) (Rider, error)
}

// PostgresRepository implements Repository using pgxpool.
type PostgresRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresRepository returns a PostgresRepository backed by the given pool.
func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

func (r *PostgresRepository) Create(ctx context.Context, rd Rider) (Rider, error) {
	const q = `
		INSERT INTO riders (name, email, password_hash, phone)
		VALUES ($1, $2, $3, $4)
		RETURNING id, name, email, password_hash, phone, created_at`

	var out Rider
	err := r.pool.QueryRow(ctx, q, rd.Name, rd.Email, rd.PasswordHash, rd.Phone).Scan(
		&out.ID, &out.Name, &out.Email, &out.PasswordHash, &out.Phone, &out.CreatedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return Rider{}, ErrDuplicateEmail
		}
		return Rider{}, err
	}
	return out, nil
}

func (r *PostgresRepository) GetByEmail(ctx context.Context, email string) (Rider, error) {
	const q = `SELECT id, name, email, password_hash, phone, created_at FROM riders WHERE email = $1`

	var out Rider
	err := r.pool.QueryRow(ctx, q, email).Scan(
		&out.ID, &out.Name, &out.Email, &out.PasswordHash, &out.Phone, &out.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Rider{}, ErrNotFound
	}
	if err != nil {
		return Rider{}, err
	}
	return out, nil
}

func (r *PostgresRepository) GetByID(ctx context.Context, id string) (Rider, error) {
	const q = `SELECT id, name, email, password_hash, phone, created_at FROM riders WHERE id = $1`

	var out Rider
	err := r.pool.QueryRow(ctx, q, id).Scan(
		&out.ID, &out.Name, &out.Email, &out.PasswordHash, &out.Phone, &out.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Rider{}, ErrNotFound
	}
	if err != nil {
		return Rider{}, err
	}
	return out, nil
}

func isUniqueViolation(err error) bool {
	var pgErr interface{ SQLState() string }
	if errors.As(err, &pgErr) {
		return pgErr.SQLState() == "23505"
	}
	return false
}
