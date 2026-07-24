// Package postgres provides shared PostgreSQL connection pool setup via
// pgxpool for all GeoDispatch services.
package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Config holds pgxpool connection settings.
type Config struct {
	URL     string
	MinConn int32
	MaxConn int32
}

// NewPool creates and validates a pgxpool.Pool using the given config.
func NewPool(ctx context.Context, cfg Config) (*pgxpool.Pool, error) {
	poolCfg, err := pgxpool.ParseConfig(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("parse postgres url: %w", err)
	}
	if cfg.MinConn > 0 {
		poolCfg.MinConns = cfg.MinConn
	}
	if cfg.MaxConn > 0 {
		poolCfg.MaxConns = cfg.MaxConn
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("create postgres pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return pool, nil
}
