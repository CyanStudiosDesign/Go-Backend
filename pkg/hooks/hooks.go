// Package hooks extends generated CRUD. Before hooks run inside the transaction;
// After hooks run only after commit. Use the durable event outbox for delivery.
package hooks

import (
	"context"
	"database/sql"
	"log/slog"
	"sync"
)

type depthKey struct{}

func WithDepth(ctx context.Context, depth int) context.Context {
	return context.WithValue(ctx, depthKey{}, depth)
}
func Depth(ctx context.Context) int { depth, _ := ctx.Value(depthKey{}).(int); return depth }

type Event struct {
	Context     context.Context
	ScriptDepth int
	Children    []Event
	Collection  string
	Operation   string
	ID          int
	Actor       string
	Before      map[string]any
	Values      map[string]any
	After       map[string]any
}
type Before func(context.Context, *sql.Tx, *Event) error
type After func(context.Context, Event)
type registration struct {
	collection string
	before     Before
	after      After
}

var mu sync.RWMutex
var registered []registration

// Register is intended for custom-server startup. Empty collection matches all.
func Register(collection string, before Before, after After) {
	mu.Lock()
	defer mu.Unlock()
	registered = append(registered, registration{collection, before, after})
}
func RunBefore(ctx context.Context, tx *sql.Tx, e *Event) error {
	mu.RLock()
	items := append([]registration{}, registered...)
	mu.RUnlock()
	for _, h := range items {
		if (h.collection == "" || h.collection == e.Collection) && h.before != nil {
			if err := h.before(ctx, tx, e); err != nil {
				return err
			}
		}
	}
	return nil
}
func RunAfter(ctx context.Context, e Event) {
	mu.RLock()
	items := append([]registration{}, registered...)
	mu.RUnlock()
	for _, h := range items {
		if (h.collection == "" || h.collection == e.Collection) && h.after != nil {
			func() {
				defer func() {
					if recover() != nil {
						slog.Error("after-commit hook panicked", "collection", e.Collection)
					}
				}()
				h.after(ctx, e)
			}()
		}
	}
}
