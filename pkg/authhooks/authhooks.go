// Package authhooks extends application-user lifecycle operations in custom Go builds.
// Before handlers can veto and use the supplied transaction. After handlers run
// after commit. Events never contain passwords or authentication tokens.
package authhooks

import (
	"context"
	"database/sql"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/hooks"
	"log/slog"
	"sync"
)

type Event struct {
	Children  *[]hooks.Event
	Operation string
	UserID    string
	Email     string
}
type Before func(context.Context, *sql.Tx, Event) error
type After func(context.Context, Event)
type registration struct {
	operation string
	before    Before
	after     After
}

var mu sync.RWMutex
var handlers []registration

func Register(operation string, before Before, after After) {
	mu.Lock()
	defer mu.Unlock()
	handlers = append(handlers, registration{operation, before, after})
}
func snapshot() []registration {
	mu.RLock()
	defer mu.RUnlock()
	return append([]registration{}, handlers...)
}
func RunBefore(ctx context.Context, tx *sql.Tx, event Event) error {
	for _, h := range snapshot() {
		if (h.operation == "" || h.operation == event.Operation) && h.before != nil {
			if err := h.before(ctx, tx, event); err != nil {
				return err
			}
		}
	}
	return nil
}
func RunAfter(ctx context.Context, event Event) {
	for _, h := range snapshot() {
		if (h.operation == "" || h.operation == event.Operation) && h.after != nil {
			func() {
				defer func() {
					if recover() != nil {
						slog.Error("authentication after hook panicked", "operation", event.Operation)
					}
				}()
				h.after(ctx, event)
			}()
		}
	}
}
