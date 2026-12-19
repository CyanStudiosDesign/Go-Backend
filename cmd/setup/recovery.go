package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/CyanStudiosDesign/Go-Backend/internal/auth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/config"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/pgcluster"
)

// Keep this baseline in sync with the released CLI exercised by release CI.
const minimumCLI = "1.1.0"

func recoverAdmin(ctx context.Context, cfg *config.Config, action string, id int, email string, reuse bool) (resultErr error) {
	if action != "list" && action != "set-email" && action != "reset-password" {
		return errors.New("unknown admin recovery action")
	}
	if action != "list" && id <= 0 {
		return errors.New("a positive admin ID is required")
	}
	value := email
	if action == "reset-password" {
		value = os.Getenv("GB_ADMIN_PASSWORD")
		if value == "" {
			return errors.New("admin password is required")
		}
	}
	dsn := cfg.ExternalDSN
	if cfg.Mode == config.ModeEmbedded {
		if _, err := os.Stat(filepath.Join(cfg.Embedded.DataPath, "PG_VERSION")); err != nil {
			return errors.New("no initialized embedded PostgreSQL database found")
		}
		cluster := pgcluster.New(cfg.Embedded)
		if !reuse {
			if err := cluster.Start(); err != nil {
				return err
			}
			defer func() { resultErr = errors.Join(resultErr, cluster.Stop()) }()
		}
		dsn = cluster.DSN()
	}
	if err := db.ConnectDB(dsn); err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	service := auth.New(db.DB())
	if action == "list" {
		admins, err := service.ListAdmins(ctx)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(admins)
	}
	admin, err := service.RecoverAdmin(ctx, id, action, value)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(admin)
}
