// A custom server showing transaction-aware validation hooks and background tasks.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/authhooks"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/backend"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/hooks"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/jobs"
	"log"
	"log/slog"
	"strings"
)

func main() {
	authhooks.Register("", func(ctx context.Context, tx *sql.Tx, event authhooks.Event) error {
		// This hook may veto an operation; use tx for transactional database work.
		if event.Operation == "signup" && strings.HasPrefix(event.Email, "blocked-hook-") {
			return fmt.Errorf("account signup is restricted")
		}
		return nil
	}, func(ctx context.Context, event authhooks.Event) {
		slog.Info("authentication committed", "operation", event.Operation, "user_id", event.UserID)
	})

	hooks.Register("", func(ctx context.Context, tx *sql.Tx, event *hooks.Event) error {
		// Add collection-specific business rules here. tx can read related records
		// atomically. External side effects belong in after-commit hooks or jobs.
		if strings.HasSuffix(event.Collection, "_products") && event.Values["name"] == "blocked by hook" {
			return fmt.Errorf("this product name is reserved")
		}
		return nil
	}, func(ctx context.Context, event hooks.Event) {
		slog.Info("record committed", "collection", event.Collection, "operation", event.Operation, "id", event.ID)
	})
	jobs.Register("reminder", func(ctx context.Context, payload json.RawMessage) error {
		// Your handler should honor ctx and deduplicate retries using the event ID.
		if err := ctx.Err(); err != nil {
			return err
		}
		slog.Info("reminder task handled")
		return nil
	})
	if err := backend.Run(); err != nil {
		log.Fatal(err)
	}
}
