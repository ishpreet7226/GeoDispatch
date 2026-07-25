package pricing

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PGRepository persists pricing history to PostgreSQL.
type PGRepository struct {
	pool *pgxpool.Pool
}

// NewPGRepository constructs a PGRepository.
func NewPGRepository(pool *pgxpool.Pool) *PGRepository {
	return &PGRepository{pool: pool}
}

// InsertPricingHistory persists one pricing computation result to
// pricing_history, per docs/pricing-service.md's Data Model section.
func (r *PGRepository) InsertPricingHistory(ctx context.Context, row pricingHistoryRow) error {
	const q = `
		INSERT INTO pricing_history (region_id, multiplier, driver_count, request_count)
		VALUES ($1, $2, $3, $4)`
	if _, err := r.pool.Exec(ctx, q, row.RegionID, row.Multiplier, row.DriverCount, row.RequestCount); err != nil {
		return fmt.Errorf("insert pricing_history: %w", err)
	}
	return nil
}
