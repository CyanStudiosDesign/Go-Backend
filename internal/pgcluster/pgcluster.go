package pgcluster

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
	"github.com/lib/pq"

	"github.com/CyanStudiosDesign/Go-Backend/internal/config"
)

const V = embeddedpostgres.V18

type Cluster struct {
	ep  *embeddedpostgres.EmbeddedPostgres
	cfg config.EmbeddedConfig
}

func New(cfg config.EmbeddedConfig) *Cluster {
	ep := embeddedpostgres.NewDatabase(
		embeddedpostgres.DefaultConfig().
			Version(V).
			Port(uint32(cfg.Port)).
			// Always let the library verify template1, which initdb creates
			// before any ordinary database (including postgres).
			// It only creates a custom database when PGDATA is brand new, so
			// asking it to health-check cfg.Database leaves a reused cluster
			// stuck until timeout if an earlier first run was interrupted.
			Database("template1").
			Username(cfg.Username).
			Password(cfg.Password).
			DataPath(cfg.DataPath).
			CachePath(filepath.Join(cfg.RuntimePath, "cache")).
			RuntimePath(filepath.Join(cfg.RuntimePath, "extracted")).
			StartTimeout(60 * time.Second),
	)

	return &Cluster{
		ep:  ep,
		cfg: cfg,
	}
}

func (c *Cluster) Start() error {
	if err := c.ep.Start(); err != nil {
		if isStaleLockError(err) {
			return c.ep.Start()
		}

		return fmt.Errorf("starting embedded postgres: %w", err)
	}

	if err := c.ensureDatabase(); err != nil {
		_ = c.ep.Stop()
		return fmt.Errorf("ensuring database %q: %w", c.cfg.Database, err)
	}

	return nil
}

// ensureDatabase makes startup recover from a partially completed first run.
// embedded-postgres creates a configured custom database only while it is
// initializing a new PGDATA directory; it skips that step whenever PG_VERSION
// already exists. Creating the database here is safe and idempotent for both
// new and reused clusters.
func (c *Cluster) ensureDatabase() error {
	adminDSN := fmt.Sprintf(
		"host=127.0.0.1 port=%d user=%s password=%s dbname=template1 sslmode=disable",
		c.cfg.Port,
		c.cfg.Username,
		c.cfg.Password,
	)

	adminDB, err := sql.Open("postgres", adminDSN)
	if err != nil {
		return err
	}
	defer adminDB.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var exists bool
	if err := adminDB.QueryRowContext(ctx,
		"SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname = $1)",
		c.cfg.Database,
	).Scan(&exists); err != nil {
		return err
	}

	if exists {
		return nil
	}

	// Clone template0 rather than template1. The embedded-postgres health check
	// leaks its SELECT rows on template1, leaving a session attached long enough
	// for PostgreSQL to reject template1 as the source of CREATE DATABASE.
	_, err = adminDB.ExecContext(ctx,
		"CREATE DATABASE "+pq.QuoteIdentifier(c.cfg.Database)+" TEMPLATE template0",
	)
	if pqErr, ok := err.(*pq.Error); ok && pqErr.Code == "42P04" { // duplicate_database
		return nil
	}
	return err
}

func (c *Cluster) Stop() error {
	if err := c.ep.Stop(); err != nil {
		return fmt.Errorf("stopping embedded postgres: %w", err)
	}

	return nil
}

func isStaleLockError(err error) bool {
	msg := strings.ToLower(err.Error())

	return strings.Contains(msg, "lock file") ||
		strings.Contains(msg, "already running")
}

func (c *Cluster) DSN() string {
	return fmt.Sprintf(
		"host=127.0.0.1 port=%d user=%s password=%s dbname=%s sslmode=disable",
		c.cfg.Port,
		c.cfg.Username,
		c.cfg.Password,
		c.cfg.Database,
	)
}
