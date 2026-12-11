package bootstrap

import (
	"context"
	"fmt"

	"github.com/CyanStudiosDesign/Go-Backend/internal/config"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/migrate"
	"github.com/CyanStudiosDesign/Go-Backend/internal/pgcluster"
)

type Result struct {
	Cluster *pgcluster.Cluster
}

func Ensure(ctx context.Context, cfg *config.Config) (*Result, error) {
	result := &Result{}

	dsn := cfg.ExternalDSN

	if cfg.Mode == config.ModeEmbedded {
		cluster := pgcluster.New(cfg.Embedded)

		if err := cluster.Start(); err != nil {
			return nil, fmt.Errorf("starting embedded postgres: %w", err)
		}

		result.Cluster = cluster
		dsn = cluster.DSN()
	}

	if err := db.ConnectDB(dsn); err != nil {
		result.stopClusterOnError()
		return nil, fmt.Errorf("connecting to postgres: %w", err)
	}

	if cfg.PoolMaxOpen > 0 {
		db.DB().SetMaxOpenConns(cfg.PoolMaxOpen)
		db.DB().SetMaxIdleConns(cfg.PoolMaxIdle)
		db.DB().SetConnMaxLifetime(cfg.PoolLifetime)
		db.DB().SetConnMaxIdleTime(cfg.PoolIdleTime)
	}
	if err := migrate.Apply(ctx, db.DB()); err != nil {
		result.stopClusterOnError()
		return nil, fmt.Errorf("applying migrations: %w", err)
	}

	return result, nil
}

func (r *Result) stopClusterOnError() {
	if r != nil && r.Cluster != nil {
		_ = r.Cluster.Stop()
	}
}
