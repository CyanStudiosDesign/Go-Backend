// cmd/setup is an explicit, idempotent bootstrap: it ensures Postgres is
// initialized (embedded mode) or reachable (external mode), applies
// migrations, optionally seeds data, and creates the first admin account if
// none exists yet. It's safe to run more than once — everything it does is
// a no-op when already done. cmd/server also runs this same bootstrap on
// every start, so running cmd/setup first is a convenience, not a
// requirement.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/CyanStudiosDesign/Go-Backend/internal/auth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/bootstrap"
	"github.com/CyanStudiosDesign/Go-Backend/internal/config"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/migrate"
	"github.com/CyanStudiosDesign/Go-Backend/internal/pgcluster"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	// Upgrade compatibility probes must not load config, generate credentials,
	// start Postgres, or apply migrations.
	if len(os.Args) == 2 && os.Args[1] == "--runtime-info" {
		return json.NewEncoder(os.Stdout).Encode(map[string]any{
			"upgradeProtocol":   1,
			"extensionsApi":     1,
			"secretRotation":    1,
			"adminRecovery":     1,
			"minimumCliVersion": minimumCLI,
			"localProxy":        1,
			"configVersion":     1,
			"postgresMajor":     strings.Split(string(pgcluster.V), ".")[0],
		})
	}
	fs := flag.NewFlagSet("setup", flag.ExitOnError)
	migrateOnly := fs.Bool("migrate-only", false, "apply migrations without seeding or creating an admin")
	seed := fs.Bool("seed", false, "apply db/seed/seed.sql after migrating")
	adminEmail := fs.String("admin-email", os.Getenv("GB_ADMIN_EMAIL"), "create the first admin non-interactively (or GB_ADMIN_EMAIL)")
	action := fs.String("admin-action", "", "list, set-email, or reset-password")
	adminID := fs.Int("admin-id", 0, "admin ID for recovery")
	reusePostgres := fs.Bool("reuse-postgres", false, "connect to an already running embedded PostgreSQL")

	cfg, err := config.Load(fs)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	ctx := context.Background()
	if *action != "" {
		return recoverAdmin(ctx, cfg, *action, *adminID, *adminEmail, *reusePostgres)
	}

	log.Printf("bootstrapping (mode=%s)...", cfg.Mode)

	result, err := bootstrap.Ensure(ctx, cfg)
	if err != nil {
		return fmt.Errorf("bootstrap: %w", err)
	}
	defer func() {
		if result.Cluster != nil {
			if err := result.Cluster.Stop(); err != nil {
				log.Println("stopping embedded postgres:", err)
			}
		}
	}()
	defer db.Close()

	log.Println("migrations applied")
	if *migrateOnly {
		return nil
	}

	if *seed {
		if err := migrate.Seed(ctx, db.DB()); err != nil {
			return fmt.Errorf("seed: %w", err)
		}

		log.Println("seed applied")
	}

	if err := ensureAdmin(ctx, *adminEmail, os.Getenv("GB_ADMIN_PASSWORD")); err != nil {
		return fmt.Errorf("admin: %w", err)
	}

	log.Println("setup complete")
	return nil
}

func ensureAdmin(ctx context.Context, flagEmail, flagPassword string) error {
	authSvc := auth.New(db.DB())

	hasAdmin, err := authSvc.HasAdmin(ctx)
	if err != nil {
		return fmt.Errorf("checking for existing admin: %w", err)
	}

	if hasAdmin {
		log.Println("admin account already exists, skipping")
		return nil
	}

	email, password := flagEmail, flagPassword

	if email == "" || password == "" {
		email, password, err = promptForAdmin()
		if err != nil {
			return err
		}
	}

	if len(password) < 8 {
		return fmt.Errorf("password must be at least 8 characters")
	}

	if err := authSvc.CreateAdmin(ctx, email, password); err != nil {
		return fmt.Errorf("creating admin: %w", err)
	}

	log.Printf("created admin account for %s", email)

	return nil
}

func promptForAdmin() (email, password string, err error) {
	reader := bufio.NewReader(os.Stdin)

	fmt.Print("No admin account exists yet. Enter admin email: ")

	email, err = reader.ReadString('\n')
	if err != nil {
		return "", "", fmt.Errorf("reading email: %w", err)
	}
	email = strings.TrimSpace(email)

	fmt.Print("Enter admin password (min 8 characters): ")

	password, err = reader.ReadString('\n')
	if err != nil {
		return "", "", fmt.Errorf("reading password: %w", err)
	}
	password = strings.TrimSpace(password)

	return email, password, nil
}
