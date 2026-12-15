// Package jobs registers named background task handlers in custom Go builds.
package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"
)

type Handler func(context.Context, json.RawMessage) error

var mu sync.RWMutex
var handlers = map[string]Handler{}

type provider struct {
	names func() []string
	run   func(context.Context, string, json.RawMessage) error
}

var providers []provider

// RegisterProvider lets a runtime replace its project handlers without mutating Go registrations.
func RegisterProvider(names func() []string, run func(context.Context, string, json.RawMessage) error) {
	mu.Lock()
	defer mu.Unlock()
	providers = append(providers, provider{names, run})
}

func Register(name string, handler Handler) {
	mu.Lock()
	defer mu.Unlock()
	if name == "" || handler == nil {
		panic("job name and handler required")
	}
	if _, exists := handlers[name]; exists {
		panic("duplicate job handler")
	}
	handlers[name] = handler
}
func Run(ctx context.Context, name string, payload json.RawMessage) error {
	mu.RLock()
	handler := handlers[name]
	dynamic := append([]provider{}, providers...)
	mu.RUnlock()
	if handler == nil {
		for _, p := range dynamic {
			for _, candidate := range p.names() {
				if candidate == name {
					return p.run(ctx, name, payload)
				}
			}
		}
		return fmt.Errorf("job handler is not registered")
	}
	return handler(ctx, payload)
}

// Database accepts the shared pool or an existing record-hook transaction.
type Database interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Enqueue schedules an enabled integration. Passing a transaction commits the
// task atomically with the caller's business operation.
func Enqueue(ctx context.Context, database Database, integrationID int64, payload any, runAt time.Time) (int64, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	if len(raw) > 1<<20 {
		return 0, fmt.Errorf("job payload exceeds 1 MiB")
	}
	if runAt.IsZero() {
		runAt = time.Now()
	}
	var id int64
	err = database.QueryRowContext(ctx, "INSERT INTO cyan_jobs(integration_id,payload,available_at) SELECT id,$2,$3 FROM cyan_integrations WHERE id=$1 AND enabled RETURNING id", integrationID, string(raw), runAt).Scan(&id)
	return id, err
}

// Names lists task handlers registered in this custom server build.
func Names() []string {
	mu.RLock()
	defer mu.RUnlock()
	names := []string{}
	for _, p := range providers {
		names = append(names, p.names()...)
	}
	for name := range handlers {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
