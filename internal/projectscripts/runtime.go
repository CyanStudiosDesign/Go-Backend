package projectscripts

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/authhooks"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/hooks"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/jobs"
	"github.com/dop251/goja"
)

type definition struct {
	entry                                               Entry
	program                                             *goja.Program
	kind, event, collection, name, method, path, access string
}
type generationKey struct{}
type generation struct {
	build       string
	definitions []*definition
	router      *http.ServeMux
}
type Manager struct {
	directory   string
	host        Host
	current     atomic.Pointer[generation]
	mu          sync.Mutex
	lastError   string
	lastAttempt string
	active      atomic.Bool
}

var validName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)
var events = map[string]bool{"beforeCreate": true, "afterCreate": true, "beforeRead": true, "afterRead": true, "beforeUpdate": true, "afterUpdate": true, "beforeDelete": true, "afterDelete": true}
var authEvents = map[string]bool{"signup": true, "signin": true, "signout": true, "signout_all": true, "refresh": true, "password_change": true, "password_reset": true, "email_verified": true, "user_enabled": true, "user_disabled": true, "user_deleted": true}

func New(directory string, host Host) (*Manager, error) {
	m := &Manager{directory: directory, host: host}
	m.active.Store(true)
	if err := m.Reload(); err != nil {
		return nil, err
	}
	return m, nil
}
func (m *Manager) snapshot(ctx context.Context) *generation {
	if g, ok := ctx.Value(generationKey{}).(*generation); ok {
		return g
	}
	return m.current.Load()
}
func (m *Manager) Close() { m.active.Store(false) }
func (m *Manager) Status() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.current.Load()
	n := 0
	build := ""
	if g != nil {
		n = len(g.definitions)
		build = g.build
	}
	return map[string]any{"apiVersion": APIVersion, "build": build, "entries": n, "error": m.lastError}
}
func (m *Manager) Reload() (err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("extension registration: %v", p)
		}
		if err != nil {
			m.lastError = err.Error()
		} else {
			m.lastError = ""
		}
	}()
	root := filepath.Join(m.directory, ".harbour", "extensions")
	raw, err := os.ReadFile(filepath.Join(root, "manifest.json"))
	if os.IsNotExist(err) {
		for _, folder := range []string{"functions", "hooks", "jobs"} {
			missing := false
			_ = filepath.WalkDir(filepath.Join(m.directory, folder), func(path string, entry os.DirEntry, e error) error {
				if e == nil && !entry.IsDir() && (strings.HasSuffix(path, ".ts") && !strings.HasSuffix(path, ".d.ts") || strings.HasSuffix(path, ".js")) {
					missing = true
				}
				return nil
			})
			if missing {
				return fmt.Errorf("project extension sources have no compiled manifest; run cyan backend build")
			}
		}
		if m.current.Load() != nil {
			return fmt.Errorf("extension manifest removed; previous generation retained")
		}
		m.current.Store(&generation{router: http.NewServeMux()})
		return nil
	}
	if err != nil {
		return err
	}
	if len(raw) > 128<<10 {
		return fmt.Errorf("extension manifest exceeds limit")
	}
	var manifest Manifest
	if err = json.Unmarshal(raw, &manifest); err != nil {
		return err
	}
	if manifest.APIVersion != APIVersion {
		return fmt.Errorf("extension API %d is unsupported; runtime supports %d", manifest.APIVersion, APIVersion)
	}
	if len(manifest.Entries) > 128 {
		return fmt.Errorf("extension limit is 128 entrypoints")
	}
	g := &generation{build: manifest.Build, router: http.NewServeMux()}
	names := map[string]bool{}
	for _, entry := range manifest.Entries {
		if filepath.Base(entry.File) != entry.File || !strings.HasSuffix(entry.File, ".js") {
			return fmt.Errorf("invalid extension bundle path")
		}
		info, e := os.Lstat(filepath.Join(root, entry.File))
		if e != nil {
			return e
		}
		if !info.Mode().IsRegular() || info.Size() > MaxBundleBytes {
			return fmt.Errorf("invalid or oversized extension bundle")
		}
		source, e := os.ReadFile(filepath.Join(root, entry.File))
		if e != nil {
			return e
		}
		sum := sha256.Sum256(source)
		if hex.EncodeToString(sum[:]) != entry.Hash {
			return fmt.Errorf("checksum mismatch: %s", entry.Source)
		}
		program, e := goja.Compile(entry.Source, string(source), true)
		if e != nil {
			return e
		}
		d := &definition{entry: entry, program: program}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		vm, stop := newVM(ctx)
		_, e = vm.RunProgram(program)
		if e == nil {
			obj := vm.Get("HarbourEntry").ToObject(vm).Get("default")
			if goja.IsUndefined(obj) || goja.IsNull(obj) {
				e = fmt.Errorf("default export is required")
			} else {
				o := obj.ToObject(vm)
				get := func(k string) string {
					v := o.Get(k)
					if v == nil || goja.IsUndefined(v) {
						return ""
					}
					return v.String()
				}
				d.kind = get("kind")
				d.event = get("event")
				d.collection = get("collection")
				d.name = get("name")
				d.method = get("method")
				d.path = get("path")
				d.access = get("auth")
				if _, ok := goja.AssertFunction(o.Get("handler")); !ok {
					e = fmt.Errorf("handler function required")
				}
			}
		}
		stop()
		cancel()
		if e != nil {
			return fmt.Errorf("%s: %w", entry.Source, e)
		}
		switch d.kind {
		case "route":
			if entry.Kind != "route" {
				return fmt.Errorf("route must be in functions/")
			}
			switch d.method {
			case "GET", "POST", "PUT", "PATCH", "DELETE":
			default:
				return fmt.Errorf("invalid extension HTTP method")
			}
			if !strings.HasPrefix(d.path, "/") || strings.ContainsAny(d.path, "?#\r\n ") || strings.Contains(d.path, "..") || strings.Contains(d.path, "//") {
				return fmt.Errorf("invalid route path")
			}
			if d.access == "" {
				d.access = "admin"
			}
			if d.access != "admin" && d.access != "user" && d.access != "public" {
				return fmt.Errorf("invalid route authentication")
			}
			pattern := d.method + " /api/custom/project" + d.path
			g.router.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) { m.serve(d, w, r) })
		case "hook":
			if entry.Kind != "hook" || !events[d.event] {
				return fmt.Errorf("invalid CRUD hook")
			}
		case "authHook":
			if entry.Kind != "hook" || !validAuthEvent(d.event) {
				return fmt.Errorf("invalid authentication hook")
			}
		case "job":
			if entry.Kind != "job" || !validName.MatchString(d.name) || names[d.name] {
				return fmt.Errorf("invalid or duplicate project job name")
			}
			names[d.name] = true
		default:
			return fmt.Errorf("%s: use defineRoute, defineHook, defineAuthHook or defineJob", entry.Source)
		}
		g.definitions = append(g.definitions, d)
	}
	m.current.Store(g)
	return nil
}
func validAuthEvent(event string) bool {
	for _, prefix := range []string{"before:", "after:"} {
		if strings.HasPrefix(event, prefix) {
			return authEvents[strings.TrimPrefix(event, prefix)]
		}
	}
	return false
}
func newVM(ctx context.Context) (*goja.Runtime, func()) {
	vm := goja.New()
	vm.SetMaxCallStackSize(256)
	stop := context.AfterFunc(ctx, func() { vm.Interrupt(ctx.Err()) })
	return vm, func() { stop() }
}
func await(vm *goja.Runtime, value goja.Value) (goja.Value, error) {
	if p, ok := value.Export().(*goja.Promise); ok {
		switch p.State() {
		case goja.PromiseStateFulfilled:
			return p.Result(), nil
		case goja.PromiseStateRejected:
			return nil, fmt.Errorf("%s", p.Result().String())
		default:
			return nil, fmt.Errorf("pending promises are unsupported; use Harbour host APIs, not timers or Node async APIs")
		}
	}
	return value, nil
}
func jsonValue(vm *goja.Runtime, v any) goja.Value {
	raw, e := json.Marshal(v)
	if e != nil {
		panic(vm.NewGoError(e))
	}
	var out any
	if e = json.Unmarshal(raw, &out); e != nil {
		panic(vm.NewGoError(e))
	}
	return vm.ToValue(out)
}
func decode(value goja.Value, out any) error {
	raw, e := json.Marshal(value.Export())
	if e != nil {
		return e
	}
	if len(raw) > 1<<20 {
		return fmt.Errorf("extension value exceeds 1 MiB")
	}
	return json.Unmarshal(raw, out)
}

func (m *Manager) invoke(ctx context.Context, tx *sql.Tx, r *http.Request, d *definition, event map[string]any) (result any, children []hooks.Event, err error) {
	if hooks.Depth(ctx) >= 8 {
		return nil, nil, fmt.Errorf("extension recursion limit exceeded")
	}
	ctx = context.WithValue(ctx, generationKey{}, m.snapshot(ctx))
	ctx = hooks.WithDepth(ctx, hooks.Depth(ctx)+1)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	session, err := m.host.Begin(ctx, tx, r)
	if err != nil {
		return nil, nil, err
	}
	success := false
	defer func() {
		events, e := session.Finish(success)
		children = events
		if err == nil {
			err = e
		}
	}()
	vm, stop := newVM(ctx)
	defer stop()
	if _, err = vm.RunProgram(d.program); err != nil {
		return nil, nil, err
	}
	obj := vm.Get("HarbourEntry").ToObject(vm).Get("default").ToObject(vm)
	handler, ok := goja.AssertFunction(obj.Get("handler"))
	if !ok {
		return nil, nil, fmt.Errorf("handler missing")
	}
	data := jsonValue(vm, event)
	contextObject := m.executionContext(vm, ctx, session, r, false)
	value, e := handler(goja.Undefined(), contextObject, data)
	if e != nil {
		return nil, nil, e
	}
	value, e = await(vm, value)
	if e != nil {
		return nil, nil, e
	}
	if event != nil {
		if e = decode(data, &event); e != nil {
			return nil, nil, e
		}
	}
	if !goja.IsUndefined(value) {
		if err = decode(value, &result); err != nil {
			return nil, nil, err
		}
	}
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if d.kind == "route" {
		raw, e := json.Marshal(result)
		var response Response
		if e != nil || len(raw) > 1<<20 || json.Unmarshal(raw, &response) != nil || response.Status < 200 || response.Status > 599 {
			return nil, nil, fmt.Errorf("route must return a bounded ctx.json response")
		}
		success = response.Status < 400
	} else {
		success = true
	}
	return result, nil, nil
}

func (m *Manager) executionContext(vm *goja.Runtime, ctx context.Context, session Session, r *http.Request, system bool) *goja.Object {
	obj := vm.NewObject()
	host := func(method string) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			args := []any{}
			for _, v := range call.Arguments {
				var arg any
				if err := decode(v, &arg); err != nil {
					panic(vm.NewGoError(err))
				}
				args = append(args, arg)
			}
			value, err := session.Call(ctx, system, method, args)
			if err != nil {
				status := 500
				switch {
				case errors.Is(err, db.ErrForbidden):
					status = 403
				case errors.Is(err, db.ErrNotFound):
					status = 404
				case errors.Is(err, db.ErrInvalid):
					status = 400
				case errors.Is(err, context.DeadlineExceeded):
					status = 504
				}
				exception := vm.NewGoError(err)
				exception.Set("status", status)
				panic(exception)
			}
			return jsonValue(vm, value)
		}
	}
	records := vm.NewObject()
	for _, method := range []string{"list", "listPage", "get", "create", "update", "delete"} {
		records.Set(method, host("records."+method))
	}
	obj.Set("records", records)
	// db is the fluent query surface for custom JavaScript routes. It delegates
	// to the same permission-aware records pipeline used by generated APIs.
	queryAPI := vm.NewObject()
	queryAPI.Set("from", func(call goja.FunctionCall) goja.Value {
		table := call.Argument(0).String()
		if table == "" { panic(vm.NewTypeError("db.from requires a collection name")) }
		options := map[string]any{}
		builder := vm.NewObject()
		builder.Set("select", func(inner goja.FunctionCall) goja.Value {
			var fields []string
			if err := decode(inner.Argument(0), &fields); err != nil || len(fields) == 0 { panic(vm.NewTypeError("select requires a non-empty field array")) }
			options["select"] = fields
			return builder
		})
		builder.Set("expand", func(inner goja.FunctionCall) goja.Value {
			var relations []string
			if _, ok := inner.Argument(0).Export().(string); ok {
				relations = []string{inner.Argument(0).String()}
			} else if err := decode(inner.Argument(0), &relations); err != nil || len(relations) == 0 { panic(vm.NewTypeError("expand requires a relation name or array")) }
			options["expand"] = relations
			return builder
		})
		builder.Set("where", func(inner goja.FunctionCall) goja.Value {
			field, operator := inner.Argument(0).String(), inner.Argument(1).String()
			if field == "" || operator == "" { panic(vm.NewTypeError("where requires a field and operator")) }
			filter, _ := options["filter"].(map[string]any)
			if filter == nil { filter = map[string]any{} }
			filter[field] = map[string]any{operator: inner.Argument(2).Export()}
			options["filter"] = filter
			return builder
		})
		builder.Set("orderBy", func(inner goja.FunctionCall) goja.Value {
			field := inner.Argument(0).String()
			if field == "" { panic(vm.NewTypeError("orderBy requires a field")) }
			if strings.ToLower(inner.Argument(1).String()) == "desc" { field = "-" + field }
			options["sort"] = appendStringOption(options["sort"], field)
			return builder
		})
		builder.Set("paginate", func(inner goja.FunctionCall) goja.Value {
			var page map[string]any
			if !goja.IsUndefined(inner.Argument(0)) && !goja.IsNull(inner.Argument(0)) {
				if err := decode(inner.Argument(0), &page); err != nil { panic(vm.NewTypeError("invalid pagination options")) }
				for key, value := range page {
					if key == "limit" { options["perPage"] = value } else { options[key] = value }
				}
			}
			return host("records.listPage")(goja.FunctionCall{Arguments: []goja.Value{vm.ToValue(table), jsonValue(vm, options)}})
		})
		return builder
	})
	obj.Set("db", queryAPI)
	store := vm.NewObject()
	for _, method := range []string{"get", "list", "signedUrl"} {
		store.Set(method, host("storage."+method))
	}
	obj.Set("storage", store)
	job := vm.NewObject()
	job.Set("enqueue", host("jobs.enqueue"))
	obj.Set("jobs", job)
	obj.Set("asSystem", func() goja.Value {
		slog.Warn("project extension requested system access")
		return m.executionContext(vm, ctx, session, r, true)
	})
	obj.Set("json", func(body goja.Value, status int) goja.Value {
		if status == 0 {
			status = 200
		}
		return vm.ToValue(map[string]any{"status": status, "body": body.Export()})
	})
	obj.Set("fail", func(status int, message string) {
		if status < 400 || status > 599 {
			status = 400
		}
		e := vm.NewGoError(fmt.Errorf("%s", message))
		e.Set("status", status)
		e.Set("publicMessage", message)
		panic(e)
	})
	obj.Set("transaction", func(call goja.FunctionCall) goja.Value {
		fn, ok := goja.AssertFunction(call.Argument(0))
		if !ok {
			panic(vm.NewTypeError("transaction requires a function"))
		}
		value, err := fn(goja.Undefined(), obj)
		if err == nil {
			value, err = await(vm, value)
		}
		if err != nil {
			_, _ = session.Call(ctx, system, "rollback", nil)
			panic(vm.NewGoError(err))
		}
		return value
	})
	logger := vm.NewObject()
	for _, level := range []string{"info", "warn", "error"} {
		logger.Set(level, func(call goja.FunctionCall) goja.Value {
			message := call.Argument(0).String()
			if len(message) > 4096 {
				message = message[:4096]
			}
			slog.Log(ctx, map[string]slog.Level{"info": slog.LevelInfo, "warn": slog.LevelWarn, "error": slog.LevelError}[level], message, "source", "project-extension")
			return goja.Undefined()
		})
	}
	obj.Set("log", logger)
	obj.Set("config", host("config"))
	user, _ := session.Call(ctx, false, "user", nil)
	obj.Set("user", jsonValue(vm, user))
	request := vm.NewObject()
	if r != nil {
		request.Set("method", r.Method)
		request.Set("path", r.URL.Path)
		request.Set("param", func(name string) string { return r.PathValue(name) })
		request.Set("query", func(name string) string { return r.URL.Query().Get(name) })
	}
	request.Set("json", host("request.json"))
	obj.Set("request", request)
	return obj
}

func appendStringOption(existing any, value string) []string {
	if values, ok := existing.([]string); ok {
		return append(values, value)
	}
	return []string{value}
}
func (m *Manager) serve(d *definition, w http.ResponseWriter, r *http.Request) {
	target, _, err := m.host.Authorize(r, d.access)
	if err != nil {
		http.Error(w, "authentication required", 401)
		return
	}
	result, _, err := m.invoke(target.Context(), nil, target, d, nil)
	if err != nil {
		slog.Error("project route failed", "source", d.entry.Source, "error", err)
		status := 500
		message := "project route failed"
		var exception *goja.Exception
		if errors.As(err, &exception) {
			object, ok := exception.Value().(*goja.Object)
			if ok {
				public := object.Get("publicMessage")
				if public != nil && !goja.IsUndefined(public) {
					message = public.String()
					if len(message) > 512 {
						message = message[:512]
					}
				}
				v := object.Get("status")
				if v != nil && v.ToInteger() >= 400 && v.ToInteger() <= 599 {
					status = int(v.ToInteger())
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"error": message})
		return
	}
	raw, _ := json.Marshal(result)
	var response Response
	if json.Unmarshal(raw, &response) != nil || response.Status < 200 || response.Status > 599 {
		http.Error(w, "route must return ctx.json(body, status)", 500)
		return
	}
	encoded, err := json.Marshal(response.Body)
	if err != nil || len(encoded) > 1<<20 {
		http.Error(w, "extension response exceeds limit", 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(response.Status)
	w.Write(encoded)
}
func (m *Manager) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/custom/project/") {
			g := m.current.Load()
			g.router.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), generationKey{}, g)))
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), generationKey{}, m.current.Load())))
	})
}
func (m *Manager) ControlHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			if err := m.Reload(); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(m.Status())
	})
}

func (m *Manager) Register() {
	hooks.Register("", func(ctx context.Context, tx *sql.Tx, event *hooks.Event) error {
		if !m.active.Load() {
			return nil
		}
		event.Context = context.WithoutCancel(ctx)
		name := "before" + strings.ToUpper(event.Operation[:1]) + event.Operation[1:]
		for _, d := range m.snapshot(ctx).definitions {
			if d.kind != "hook" || d.event != name || d.collection != "" && d.collection != event.Collection {
				continue
			}
			data := recordEvent(event)
			_, children, err := m.invoke(ctx, tx, nil, d, data)
			if err != nil {
				return err
			}
			event.Children = append(event.Children, children...)
			if values, ok := data["values"].(map[string]any); ok {
				event.Values = values
			}
		}
		return nil
	}, func(ctx context.Context, event hooks.Event) {
		if !m.active.Load() {
			return
		}
		name := "after" + strings.ToUpper(event.Operation[:1]) + event.Operation[1:]
		for _, d := range m.snapshot(ctx).definitions {
			if d.kind == "hook" && d.event == name && (d.collection == "" || d.collection == event.Collection) {
				if _, _, err := m.invoke(ctx, nil, nil, d, recordEvent(&event)); err != nil {
					slog.Error("project after hook failed", "source", d.entry.Source, "error", err)
				}
			}
		}
	})
	authhooks.Register("", func(ctx context.Context, tx *sql.Tx, event authhooks.Event) error {
		return m.authEvent(ctx, tx, event, "before:")
	}, func(ctx context.Context, event authhooks.Event) {
		if err := m.authEvent(ctx, nil, event, "after:"); err != nil {
			slog.Error("project auth hook failed", "error", err)
		}
	})
	jobs.RegisterProvider(func() []string {
		if !m.active.Load() {
			return nil
		}
		names := []string{}
		for _, d := range m.current.Load().definitions {
			if d.kind == "job" {
				names = append(names, "project."+d.name)
			}
		}
		return names
	}, func(ctx context.Context, name string, payload json.RawMessage) error {
		if !m.active.Load() {
			return fmt.Errorf("project runtime stopped")
		}
		for _, d := range m.snapshot(ctx).definitions {
			if d.kind == "job" && "project."+d.name == name {
				var value any
				if err := json.Unmarshal(payload, &value); err != nil {
					return err
				}
				_, _, err := m.invoke(ctx, nil, nil, d, map[string]any{"payload": value})
				return err
			}
		}
		return fmt.Errorf("project job not found")
	})
}
func recordEvent(e *hooks.Event) map[string]any {
	return map[string]any{"collection": e.Collection, "operation": e.Operation, "id": e.ID, "actor": e.Actor, "values": e.Values, "before": e.Before, "after": e.After}
}
func (m *Manager) authEvent(ctx context.Context, tx *sql.Tx, event authhooks.Event, phase string) error {
	if !m.active.Load() {
		return nil
	}
	for _, d := range m.snapshot(ctx).definitions {
		if d.kind == "authHook" && d.event == phase+event.Operation {
			_, children, err := m.invoke(ctx, tx, nil, d, map[string]any{"operation": event.Operation, "userId": event.UserID, "email": event.Email})
			if err != nil {
				return err
			}
			if tx != nil && len(children) > 0 {
				if event.Children == nil {
					return fmt.Errorf("authentication transaction has no event journal")
				}
				*event.Children = append(*event.Children, children...)
			}
		}
	}
	return nil
}
