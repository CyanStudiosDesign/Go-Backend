package pgcluster

import (
	"context"
	"database/sql"
	"fmt"
	"os"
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
			Logger(os.Stderr).
			Port(uint32(cfg.Port)).
			// postgres exists after initdb and is the library's special case
			// that skips CREATE DATABASE. Using template1 causes first-run
			// startup to fail because the library tries to create it again.
			// Create the application database ourselves for recoverable setup.
			Database("postgres").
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
	if err := validateExistingData(c.cfg.DataPath); err != nil {
		return err
	}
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

// Never let the embedded library reinitialize a nonempty data directory when
// restoring an incompatible or incomplete cluster.
func validateExistingData(directory string) error {
	version, err := os.ReadFile(filepath.Join(directory, "PG_VERSION"))
	if err == nil {
		major := strings.Split(string(V), ".")[0]
		if strings.TrimSpace(string(version)) != major {
			return fmt.Errorf("Postgres data major version %q does not match runtime %s; migrate the database separately", strings.TrimSpace(string(version)), major)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return fmt.Errorf("reading Postgres data version: %w", err)
	}
	entries, err := os.ReadDir(directory)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("Postgres data directory is nonempty but has no PG_VERSION; inspect or restore it before startup")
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
		"host=127.0.0.1 port=%d user=%s password=%s dbname=postgres sslmode=disable",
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

	// Clone the pristine template0, independent of health-check connections.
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
