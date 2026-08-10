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
)

func main() {
	fs := flag.NewFlagSet("setup", flag.ExitOnError)
	seed := fs.Bool("seed", false, "apply db/seed/seed.sql after migrating")
	adminEmail := fs.String("admin-email", "", "create the first admin non-interactively with this email (requires --admin-password)")
	adminPassword := fs.String("admin-password", "", "password for --admin-email")

	cfg, err := config.Load(fs)
	if err != nil {
		log.Fatal("config: ", err)
	}

	ctx := context.Background()

	log.Printf("bootstrapping (mode=%s)...", cfg.Mode)

	result, err := bootstrap.Ensure(ctx, cfg)
	if err != nil {
		log.Fatal("bootstrap: ", err)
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

	if *seed {
		if err := migrate.Seed(ctx, db.DB()); err != nil {
			log.Fatal("seed: ", err)
		}

		log.Println("seed applied")
	}

	if err := ensureAdmin(ctx, *adminEmail, *adminPassword); err != nil {
		log.Fatal("admin: ", err)
	}

	log.Println("setup complete")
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
