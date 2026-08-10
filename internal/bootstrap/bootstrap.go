// Package bootstrap is the shared glue used by both cmd/setup and
// cmd/server: bring up Postgres (embedded mode only), connect, and apply
// pending migrations.
package bootstrap

import (
	"context"
	"fmt"

	"github.com/CyanStudiosDesign/Go-Backend/internal/config"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/migrate"
	"github.com/CyanStudiosDesign/Go-Backend/internal/pgcluster"
)

// Result carries anything the caller needs after a successful bootstrap.
type Result struct {
	// Cluster is non-nil only in embedded mode. The caller owns its
	// lifecycle from here and must Stop() it on shutdown.
	Cluster *pgcluster.Cluster
}

func Ensure(ctx context.Context, cfg *config.Config) (*Result, error) {
	var result Result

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

	if err := migrate.Apply(ctx, db.DB()); err != nil {
		result.stopClusterOnError()
		return nil, fmt.Errorf("applying migrations: %w", err)
	}

	return &result, nil
}

func (r *Result) stopClusterOnError() {
	if r.Cluster != nil {
		_ = r.Cluster.Stop()
	}
}
