// Package extensions provides the supported custom route interface for custom builds.
package extensions

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
)

type Access string

const (
	Admin         Access = "admin"
	Authenticated Access = "authenticated"
	Public        Access = "public"
)

type Setting struct {
	Enabled bool
	Config  json.RawMessage
}
type Extension interface {
	Name() string
	Register(*App) error
}
type App struct {
	DB          *sql.DB
	name        string
	mux         *http.ServeMux
	admin, user func(http.Handler) http.Handler
	settings    func(string) (Setting, error)
}
type identityKey struct{}

func WithUserID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}
func UserID(ctx context.Context) string         { id, _ := ctx.Value(identityKey{}).(string); return id }
func (a *App) Config() (json.RawMessage, error) { s, err := a.settings(a.name); return s.Config, err }

// Handle namespaces every route under /api/custom/<name>. Empty access means admin.
func (a *App) Handle(method, path string, access Access, handler http.Handler) error {
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD":
	default:
		return fmt.Errorf("unsupported route method")
	}
	if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#\r\n ") || strings.Contains(path, "..") || strings.Contains(path, "//") {
		return fmt.Errorf("invalid extension path")
	}
	switch access {
	case "", Admin:
		handler = a.admin(handler)
	case Authenticated:
		handler = a.user(handler)
	case Public:
	default:
		return fmt.Errorf("invalid route access")
	}
	next := handler
	handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, err := a.settings(a.name)
		if err != nil {
			http.Error(w, "configuration unavailable", 503)
			return
		}
		if !s.Enabled {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
	a.mux.Handle(method+" /api/custom/"+a.name+path, handler)
	return nil
}

var mu sync.Mutex
var registered []Extension

func Register(extension Extension) {
	mu.Lock()
	defer mu.Unlock()
	registered = append(registered, extension)
}
func Mount(mux *http.ServeMux, db *sql.DB, admin, user func(http.Handler) http.Handler, settings func(string) (Setting, error)) (err error) {
	mu.Lock()
	items := append([]Extension{}, registered...)
	mu.Unlock()
	seen := map[string]bool{}
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("extension route registration failed: %v", recovered)
		}
	}()
	for _, extension := range items {
		name := extension.Name()
		if !regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`).MatchString(name) || seen[name] {
			return fmt.Errorf("invalid or duplicate extension name %q", name)
		}
		seen[name] = true
		if err = extension.Register(&App{DB: db, name: name, mux: mux, admin: admin, user: user, settings: settings}); err != nil {
			return fmt.Errorf("extension %s: %w", name, err)
		}
	}
	return nil
}
func Names() []string {
	mu.Lock()
	defer mu.Unlock()
	names := []string{}
	for _, e := range registered {
		names = append(names, e.Name())
	}
	return names
}
