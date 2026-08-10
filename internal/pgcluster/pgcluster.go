// Package pgcluster manages the lifecycle of a locally embedded Postgres
// instance (download, initdb, start, stop) for "embedded" mode. It is not
// used in "external" mode, where the caller supplies their own DSN.
package pgcluster

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"

	"github.com/CyanStudiosDesign/Go-Backend/internal/config"
)

// V is the pinned Postgres version. 18.3.0+ ships native arm64 binaries for
// macOS (Apple Silicon) instead of requiring Rosetta 2, so this must stay at
// or above that version.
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
			Database(cfg.Database).
			Username(cfg.Username).
			Password(cfg.Password).
			DataPath(cfg.DataPath).
			CachePath(filepath.Join(cfg.RuntimePath, "cache")).
			RuntimePath(filepath.Join(cfg.RuntimePath, "extracted")).
			StartTimeout(30 * time.Second),
	)

	return &Cluster{ep: ep, cfg: cfg}
}

// Start initializes the cluster on first run (downloading Postgres binaries
// if they aren't already cached) and starts it. It is safe to call
// repeatedly across process restarts: an already-initialized data directory
// is reused rather than recreated.
func (c *Cluster) Start() error {
	if err := c.ep.Start(); err != nil {
		if isStaleLockError(err) {
			// A prior crash (e.g. kill -9) can leave postmaster.pid
			// referencing a dead process. Postgres normally detects and
			// clears this itself on the next start; if it didn't, one
			// retry after Stop (which is a no-op cleanup here) is enough
			// to recover without requiring manual intervention.
			return c.ep.Start()
		}

		return fmt.Errorf("starting embedded postgres: %w", err)
	}

	return nil
}

func (c *Cluster) Stop() error {
	if err := c.ep.Stop(); err != nil {
		return fmt.Errorf("stopping embedded postgres: %w", err)
	}

	return nil
}

func isStaleLockError(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "lock file") || strings.Contains(msg, "already running")
}

// DSN returns the connection string for this cluster, suitable for
// database/sql's lib/pq driver.
func (c *Cluster) DSN() string {
	return fmt.Sprintf(
		"host=localhost port=%d user=%s password=%s dbname=%s sslmode=disable",
		c.cfg.Port, c.cfg.Username, c.cfg.Password, c.cfg.Database,
	)
}
