package pgcluster

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"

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
			Database(cfg.Database).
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
