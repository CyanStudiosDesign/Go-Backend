package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/CyanStudiosDesign/Go-Backend/internal/auth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/objectstorage"
	"github.com/CyanStudiosDesign/Go-Backend/internal/projectauth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/projectscripts"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/hooks"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/jobs"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type scriptRequestKey struct{}
type ScriptHost struct {
	Admin            *auth.Service
	Users            *projectauth.Service
	FilesDir, Secret string
}
type scriptSession struct {
	host          *ScriptHost
	request       *http.Request
	tx            *sql.Tx
	owned, failed bool
	state         mutation
	body          any
	bodyRead      bool
}

func (h *ScriptHost) Authorize(r *http.Request, level string) (*http.Request, map[string]any, error) {
	var user map[string]any
	switch level {
	case "admin":
		cookie, err := r.Cookie(auth.CookieName)
		if err != nil {
			return nil, nil, db.ErrForbidden
		}
		admin, err := h.Admin.Validate(r.Context(), cookie.Value)
		if err != nil {
			return nil, nil, err
		}
		user = map[string]any{"id": admin.ID, "kind": "admin"}
	case "user":
		u, err := h.Users.Validate(r.Context(), projectauth.BearerToken(r))
		if err != nil {
			return nil, nil, err
		}
		user = map[string]any{"id": u.ID, "email": u.Email, "kind": "user"}
	case "public":
	default:
		return nil, nil, db.ErrForbidden
	}
	var target *http.Request
	withResolver(h.Admin, h.Users, http.HandlerFunc(func(_ http.ResponseWriter, candidate *http.Request) { target = candidate })).ServeHTTP(&authorizationWriter{header: http.Header{}}, r)
	return target, user, nil
}
func (h *ScriptHost) Begin(ctx context.Context, tx *sql.Tx, r *http.Request) (projectscripts.Session, error) {
	if tx != nil && db.DB().Stats().MaxOpenConnections < 2 {
		return nil, fmt.Errorf("project before-hooks require GB_DB_MAX_OPEN >= 4 to reserve a metadata connection")
	}
	if r == nil {
		r, _ = ctx.Value(scriptRequestKey{}).(*http.Request)
	}
	if r == nil {
		r, _ = http.NewRequestWithContext(ctx, "GET", "http://project.internal/", nil)
	} else {
		r = r.WithContext(ctx)
	}
	s := &scriptSession{host: h, request: r, tx: tx, owned: tx == nil}
	if tx == nil {
		var err error
		s.tx, err = db.BeginRecords(ctx)
		if err != nil {
			return nil, err
		}
	}
	return s, nil
}
func (s *scriptSession) Finish(success bool) ([]hooks.Event, error) {
	if s.failed {
		if s.owned {
			_ = s.tx.Rollback()
		}
		return nil, fmt.Errorf("project transaction was aborted")
	}
	if !s.owned {
		return s.state.events, nil
	}
	if !success {
		_ = s.tx.Rollback()
		return nil, nil
	}
	if err := s.tx.Commit(); err != nil {
		return nil, err
	}
	removeStoredFiles(s.request, s.state.keys)
	db.AfterCommit(s.state.events)
	return nil, nil
}
func (s *scriptSession) target(ctx context.Context, table, operation string, system bool) (*http.Request, error) {
	r := s.request.WithContext(ctx)
	if system {
		r = r.Clone(db.WithScope(r.Context(), db.Scope{Admin: true, Actor: "system:project"}))
		r.SetPathValue("collection", table)
		return r.WithContext(context.WithValue(r.Context(), currentAccessKey, access{Admin: true, Operation: operation})), nil
	}
	return resolveCollection(r, table, operation)
}
func stringArg(args []any, i int) (string, error) {
	if i >= len(args) {
		return "", db.ErrInvalid
	}
	s, ok := args[i].(string)
	if !ok {
		return "", db.ErrInvalid
	}
	return s, nil
}
func jsonArg(args []any, i int, out any) error {
	if i >= len(args) {
		return db.ErrInvalid
	}
	raw, err := json.Marshal(args[i])
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}
func (s *scriptSession) Call(ctx context.Context, system bool, method string, args []any) (any, error) {
	if s.failed {
		return nil, fmt.Errorf("project transaction has been marked for rollback")
	}
	switch method {
	case "rollback":
		s.failed = true
		return nil, nil
	case "user":
		if cookie, err := s.request.Cookie(auth.CookieName); err == nil {
			if a, err := s.host.Admin.Validate(ctx, cookie.Value); err == nil {
				return map[string]any{"id": a.ID, "kind": "admin"}, nil
			}
		}
		if u, err := s.host.Users.Validate(ctx, projectauth.BearerToken(s.request)); err == nil {
			return map[string]any{"id": u.ID, "email": u.Email, "metadata": u.Metadata, "kind": "user"}, nil
		}
		return nil, nil
	case "request.json":
		if s.bodyRead {
			return s.body, nil
		}
		s.bodyRead = true
		if s.request.Body == nil {
			return nil, nil
		}
		raw, err := io.ReadAll(io.LimitReader(s.request.Body, (1<<20)+1))
		if err != nil {
			return nil, err
		}
		if len(raw) > 1<<20 {
			return nil, db.ErrInvalid
		}
		if len(raw) == 0 {
			return nil, nil
		}
		if err = json.Unmarshal(raw, &s.body); err != nil {
			return nil, db.ErrInvalid
		}
		return s.body, nil
	case "config":
		key, err := stringArg(args, 0)
		if err != nil {
			return nil, err
		}
		if !strings.HasPrefix(key, "PROJECT_") {
			return nil, fmt.Errorf("project config keys must use the PROJECT_ prefix")
		}
		return os.Getenv(key), nil
	case "jobs.enqueue":
		if len(args) < 2 {
			return nil, db.ErrInvalid
		}
		id, err := strconv.ParseInt(fmt.Sprint(args[0]), 10, 64)
		if err != nil || id < 1 {
			return nil, db.ErrInvalid
		}
		var run time.Time
		if len(args) > 2 && args[2] != nil {
			run, err = time.Parse(time.RFC3339, fmt.Sprint(args[2]))
			if err != nil {
				return nil, db.ErrInvalid
			}
		}
		return jobs.Enqueue(ctx, s.tx, id, args[1], run)
	}
	if strings.HasPrefix(method, "storage.") {
		return s.storage(ctx, system, strings.TrimPrefix(method, "storage."), args)
	}
	if !strings.HasPrefix(method, "records.") {
		return nil, db.ErrInvalid
	}
	table, err := stringArg(args, 0)
	if err != nil {
		return nil, err
	}
	op := strings.TrimPrefix(method, "records.")
	permission := op
	if op == "list" || op == "listPage" || op == "get" {
		permission = "read"
	}
	target, err := s.target(ctx, table, permission, system)
	if err != nil {
		return nil, err
	}
	target = target.WithContext(db.WithRecordSession(target.Context(), &db.RecordSession{Tx: s.tx, Events: &s.state.events}))
	switch op {
	case "list", "listPage":
		q := url.Values{}
		if len(args) > 1 && args[1] != nil {
			opts, ok := args[1].(map[string]any)
			if !ok {
				return nil, db.ErrInvalid
			}
			for k, v := range opts {
				if k == "expand" {
					return nil, fmt.Errorf("script transaction list does not expand relationships; query the target collection explicitly")
				}
				switch k {
				case "filter":
					raw, _ := json.Marshal(v)
					q.Set(k, string(raw))
				case "sort", "select":
					if list, ok := v.([]any); ok {
						parts := []string{}
						for _, item := range list {
							parts = append(parts, fmt.Sprint(item))
						}
						q.Set(k, strings.Join(parts, ","))
					} else {
						q.Set(k, fmt.Sprint(v))
					}
				default:
					q.Set(k, fmt.Sprint(v))
				}
			}
		}
		hidden, err := queryHiddenFields(target)
		if err != nil {
			return nil, err
		}
		if err = db.ProjectRows(table, q.Get("select"), nil, hidden); err != nil {
			return nil, err
		}
		ownerColumn, owner := ownerScope(target)
		page, err := db.ListRows(target.Context(), table, q, ownerColumn, owner, hidden)
		if err != nil {
			return nil, err
		}
		if err = readFields(target, page.Items); err != nil {
			return nil, err
		}
		sanitizeRows(table, page.Items)
		if err = db.ProjectRows(table, q.Get("select"), page.Items, hidden); err != nil {
			return nil, err
		}
		if op == "list" {
			return page.Items, nil
		}
		return page, nil
	case "get", "create", "update", "delete":
		id := 0
		values := map[string]any{}
		if op != "create" {
			if len(args) < 2 {
				return nil, db.ErrInvalid
			}
			id, err = strconv.Atoi(fmt.Sprint(args[1]))
			if err != nil || id < 1 {
				return nil, db.ErrInvalid
			}
		}
		if op == "create" {
			err = jsonArg(args, 1, &values)
		} else if op == "update" {
			err = jsonArg(args, 2, &values)
		}
		if err != nil || values == nil {
			return nil, db.ErrInvalid
		}
		operation := op
		if op == "get" {
			operation = "read"
		}
		row, err := s.state.apply(s.tx, target, operation, id, values, 0)
		if err != nil {
			return nil, err
		}
		if op == "get" {
			if err = readFields(target, []map[string]any{row}); err != nil {
				return nil, err
			}
			sanitizeRow(table, row)
			return row, nil
		}
		return map[string]any{"id": row["id"], "message": "record " + op}, nil
	}
	return nil, db.ErrInvalid
}
func (s *scriptSession) storage(ctx context.Context, system bool, method string, args []any) (any, error) {
	b := bucketService{secret: s.host.Secret, admin: s.host.Admin, users: s.host.Users, store: objectstorage.Store{Directory: s.host.FilesDir + "/buckets"}}
	id, err := stringArg(args, 0)
	if err != nil {
		return nil, err
	}
	user, admin := b.identity(s.request)
	admin = admin || system
	if method == "list" {
		if !admin && user == "" {
			return nil, db.ErrForbidden
		}
		page := 1
		if len(args) > 1 {
			page, _ = strconv.Atoi(fmt.Sprint(args[1]))
		}
		if page < 1 || page > 1000000 {
			return nil, db.ErrInvalid
		}
		rows, err := s.tx.QueryContext(ctx, "SELECT id,bucket_id,filename,mime_type,size_bytes,created_at FROM storage_objects WHERE bucket_id=$1 AND deleted_at IS NULL AND ($2 OR owner_id::text=$3) ORDER BY created_at DESC,id LIMIT 50 OFFSET $4", id, admin, user, (page-1)*50)
		if err != nil {
			return nil, err
		}
		return queryMaps(rows)
	}
	object, err := b.object(ctx, id)
	if err != nil {
		return nil, err
	}
	if !admin && (user == "" || user != object.Owner) {
		return nil, db.ErrNotFound
	}
	switch method {
	case "get":
		return object, nil
	case "signedUrl":
		seconds := 60
		if len(args) > 1 {
			seconds, _ = strconv.Atoi(fmt.Sprint(args[1]))
		}
		if seconds < 1 || seconds > 900 {
			return nil, db.ErrInvalid
		}
		expiry := time.Now().Unix() + int64(seconds)
		return fmt.Sprintf("/api/storage/v1/signed/%s?expires=%d&signature=%s", object.ID, expiry, b.signature(object.ID, expiry)), nil
	}
	return nil, db.ErrInvalid
}

var _ projectscripts.Host = (*ScriptHost)(nil)
var _ hooks.Event
