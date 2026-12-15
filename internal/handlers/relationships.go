package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/CyanStudiosDesign/Go-Backend/internal/auth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"github.com/CyanStudiosDesign/Go-Backend/internal/projectauth"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/hooks"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type resolverKey struct{}
type resolver func(*http.Request, string, string) (*http.Request, error)
type authorizationWriter struct {
	header http.Header
	status int
}

func (w *authorizationWriter) Header() http.Header         { return w.header }
func (w *authorizationWriter) WriteHeader(status int)      { w.status = status }
func (w *authorizationWriter) Write(p []byte) (int, error) { return len(p), nil }
func withResolver(admin *auth.Service, users *projectauth.Service, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resolve := resolver(func(source *http.Request, table, operation string) (*http.Request, error) {
			candidate := source.Clone(source.Context())
			candidate.SetPathValue("collection", table)
			// Drop the parent scope: each expanded/nested collection is authorized afresh.
			candidate = candidate.WithContext(db.WithScope(candidate.Context(), db.Scope{}))
			var authorized *http.Request
			writer := &authorizationWriter{header: http.Header{}}
			collectionAccess(admin, users, operation, http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) { authorized = request })).ServeHTTP(writer, candidate)
			if authorized == nil {
				return nil, fmt.Errorf("%w: collection access denied", db.ErrForbidden)
			}
			return authorized, nil
		})
		candidate := r.WithContext(context.WithValue(r.Context(), resolverKey{}, resolve))
        next.ServeHTTP(w, candidate.WithContext(context.WithValue(candidate.Context(), scriptRequestKey{},candidate)))
	})
}
func resolveCollection(r *http.Request, table, operation string) (*http.Request, error) {
	resolve, _ := r.Context().Value(resolverKey{}).(resolver)
	if resolve == nil {
		if accessFromContext(r.Context()).Admin {
			candidate := r.Clone(r.Context())
			candidate.SetPathValue("collection", table)
			return candidate, nil
		}
		return nil, db.ErrForbidden
	}
	return resolve(r, table, operation)
}
func expandRows(r *http.Request, rows []map[string]any) error {
	text := r.URL.Query().Get("expand")
	if text == "" {
		return nil
	}
	if len(text) > 500 {
		return db.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	paths := strings.Split(text, ",")
	if len(paths) > 10 {
		return db.ErrInvalid
	}
	budget := expansionBudget{rows: 500, queries: 500}
	for _, path := range paths {
		parts := strings.Split(path, ".")
		if len(parts) > 3 {
			return fmt.Errorf("%w: expand is limited to three levels", db.ErrInvalid)
		}
		if err := expandPath(r, rows, parts, &budget); err != nil {
			return err
		}
	}
	return nil
}

type expansionBudget struct{ rows, queries int }

func expandPath(r *http.Request, rows []map[string]any, parts []string, budget *expansionBudget) error {
	relations, err := db.Relationships(r.PathValue("collection"))
	if err != nil {
		return err
	}
	var relation *db.Relationship
	for _, rel := range relations {
		if rel.Name == parts[0] {
			copy := rel
			relation = &copy
			break
		}
	}
	if relation == nil {
		return fmt.Errorf("%w: unknown relationship %s", db.ErrInvalid, parts[0])
	}
	hidden, err := queryHiddenFields(r)
	if err != nil {
		return err
	}
	for _, column := range relation.Columns {
		if hidden[column] {
			return db.ErrForbidden
		}
	}
	if hidden[relation.Column] {
		return db.ErrForbidden
	}
	target, err := resolveCollection(r, relation.Target, "read")
	if err != nil {
		return err
	}
	for _, row := range rows {
		expanded, _ := row["expand"].(map[string]any)
		if expanded == nil {
			expanded = map[string]any{}
			row["expand"] = expanded
		}
		if row[relation.Column] == nil {
			expanded[relation.Name] = nil
			continue
		}
		predicate := map[string]any{relation.TargetColumn: map[string]any{"eq": row[relation.Column]}}
		missing := false
		for i, column := range relation.Columns {
			if row[column] == nil {
				missing = true
				break
			}
			predicate[relation.TargetColumns[i]] = map[string]any{"eq": row[column]}
		}
		if missing {
			if relation.Many {
				expanded[relation.Name] = []any{}
			} else {
				expanded[relation.Name] = nil
			}
			continue
		}
		if relation.Through != "" {
			linkRequest, err := resolveCollection(r, relation.Through, "read")
			if err != nil {
				return err
			}
			linkHidden, err := queryHiddenFields(linkRequest)
			if err != nil {
				return err
			}
			if linkHidden[relation.ThroughSource] || linkHidden[relation.ThroughTarget] {
				return db.ErrForbidden
			}
			linkFilter, _ := json.Marshal(map[string]any{relation.ThroughSource: map[string]any{"eq": row[relation.Column]}})
			linkOwner, linkUser := ownerScope(linkRequest)
			budget.queries--
			if budget.queries < 0 {
				return db.ErrInvalid
			}
			links, err := db.ListRows(linkRequest.Context(), relation.Through, url.Values{"filter": {string(linkFilter)}, "perPage": {"100"}}, linkOwner, linkUser, linkHidden)
			if err != nil {
				return err
			}
			if links.TotalItems > 100 {
				return fmt.Errorf("%w: query junction separately for more than 100 links", db.ErrInvalid)
			}
			budget.rows -= len(links.Items)
			if budget.rows < 0 {
				return db.ErrInvalid
			}
			ids := []any{}
			for _, link := range links.Items {
				ids = append(ids, link[relation.ThroughTarget])
			}
			if len(ids) == 0 {
				expanded[relation.Name] = []any{}
				continue
			}
			predicate = map[string]any{relation.TargetColumn: map[string]any{"in": ids}}
		}
		filter, _ := json.Marshal(predicate)
		q := url.Values{"filter": {string(filter)}, "perPage": {"100"}}
		hidden, err := queryHiddenFields(target)
		if err != nil {
			return err
		}
		ownerColumn, owner := ownerScope(target)
		budget.queries--
		if budget.queries < 0 {
			return fmt.Errorf("%w: expansion query budget exceeded", db.ErrInvalid)
		}
		page, err := db.ListRows(target.Context(), relation.Target, q, ownerColumn, owner, hidden)
		if err != nil {
			return err
		}
		if page.TotalItems > 100 {
			return fmt.Errorf("%w: expanded relationship exceeds 100 records; query it separately", db.ErrInvalid)
		}
		budget.rows -= len(page.Items)
		if budget.rows < 0 {
			return fmt.Errorf("%w: expansion exceeds 500 records", db.ErrInvalid)
		}
		if len(parts) > 1 {
			if err = expandPath(target, page.Items, parts[1:], budget); err != nil {
				return err
			}
		}
		if err = readFields(target, page.Items); err != nil {
			return err
		}
		sanitizeRows(relation.Target, page.Items)
		if relation.Many {
			expanded[relation.Name] = page.Items
		} else if len(page.Items) > 0 {
			expanded[relation.Name] = page.Items[0]
		} else {
			expanded[relation.Name] = nil
		}
	}
	return nil
}

type mutation struct {
	limit  int
	events []hooks.Event
	keys   []string
	count  int
}

func writeRecord(w http.ResponseWriter, r *http.Request, operation string) {
	values := map[string]any{}
	if operation != "delete" && !httpx.ReadJSON(w, r, &values) {
		return
	}
	id := 0
	if operation != "create" {
		var ok bool
		id, ok = requestID(w, r)
		if !ok {
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	tx, err := db.BeginRecords(ctx)
	if err != nil {
		handleError(w, err)
		return
	}
	defer tx.Rollback()
	state := &mutation{}
	row, err := state.apply(tx, r, operation, id, values, 0)
	if err != nil {
		handleError(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		handleError(w, err)
		return
	}
	removeStoredFiles(r, state.keys)
	db.AfterCommit(state.events)
	status := 200
	if operation == "create" {
		status = 201
	}
	httpx.WriteJSON(w, status, map[string]any{"id": row["id"], "message": map[string]string{"create": "row created", "update": "row updated", "delete": "row deleted"}[operation]})
}
func (m *mutation) apply(tx *sql.Tx, r *http.Request, operation string, id int, values map[string]any, depth int) (map[string]any, error) {
	m.count++
	limit := m.limit
	if limit == 0 {
		limit = 100
	}
	if depth > 3 || m.count > limit {
		return nil, fmt.Errorf("%w: nested writes are limited to three levels and 100 records", db.ErrInvalid)
	}
	table := r.PathValue("collection")
	relations, err := db.Relationships(table)
	if err != nil {
		return nil, err
	}
	var parent map[string]any
	if operation != "create" {
		ownerColumn, owner := ownerScope(r)
		parent, err = db.LockRecord(r.Context(), tx, table, operation, id, ownerColumn, owner)
		if err != nil {
			return nil, err
		}
	}
	nested := map[string]any{}
	if raw, ok := values["$relations"]; ok {
		var valid bool
		nested, valid = raw.(map[string]any)
		if !valid {
			return nil, db.ErrInvalid
		}
		delete(values, "$relations")
	}
	if operation != "delete" {
		// Forward foreign keys accept {create:{...}} or {update:{...},id:N}.
		for _, rel := range relations {
			if rel.Many || len(rel.Columns) > 1 {
				continue
			}
			raw, ok := values[rel.Column].(map[string]any)
			if !ok {
				continue
			}
			nestedOperation := "create"
			childID := 0
			data, ok := raw["create"].(map[string]any)
			if !ok {
				data, ok = raw["update"].(map[string]any)
				nestedOperation = "update"
				childID, _ = strconv.Atoi(fmt.Sprint(raw["id"]))
			}
			if !ok || nestedOperation == "create" && len(raw) != 1 || nestedOperation == "update" && (len(raw) != 2 || childID < 1 || operation == "create") {
				return nil, db.ErrInvalid
			}
			child, err := resolveCollection(r, rel.Target, nestedOperation)
			if err != nil {
				return nil, err
			}
			if nestedOperation == "update" {
				ownerColumn, owner := ownerScope(child)
				existing, err := db.LockRecord(child.Context(), tx, rel.Target, "update", childID, ownerColumn, owner)
				if err != nil {
					return nil, err
				}
				if fmt.Sprint(parent[rel.Column]) != fmt.Sprint(existing[rel.TargetColumn]) {
					return nil, db.ErrForbidden
				}
			}
			result, err := m.apply(tx, child, nestedOperation, childID, data, depth+1)
			if err != nil {
				return nil, err
			}
			values[rel.Column] = result[rel.TargetColumn]
		}
		if err = materializeDefaults(values); err != nil {
			return nil, err
		}
		if err = protectOwnership(r, values, operation == "create"); err != nil {
			return nil, err
		}
		if err = writeFields(r, values, operation == "create"); err != nil {
			return nil, err
		}
	}
	ownerColumn, owner := ownerScope(r)
	// Nested-only PATCH still passes through parent hooks, validation and audit.
	row, keys, event, err := db.MutateRecord(r.Context(), tx, table, operation, id, values, ownerColumn, owner, operation == "update" && len(values) == 0 && len(nested) > 0)
	if err == nil {
		m.keys = append(m.keys, keys...)
		m.events = append(m.events, event)
	}
	if err != nil {
		return nil, err
	}
	for name, raw := range nested {
		var relation *db.Relationship
		for _, rel := range relations {
			if rel.Name == name && rel.Many {
				copy := rel
				relation = &copy
			}
		}
		if relation == nil {
			return nil, fmt.Errorf("%w: nested child writes require a reverse relationship name", db.ErrInvalid)
		}
		if len(relation.Columns) > 1 {
			return nil, fmt.Errorf("%w: mutate composite-related records through their own collection", db.ErrInvalid)
		}
		if relation.Through != "" {
			if err = m.applyLinks(tx, r, *relation, row, raw, depth); err != nil {
				return nil, err
			}
			continue
		}
		actions, ok := raw.(map[string]any)
		if !ok || operation == "delete" {
			return nil, db.ErrInvalid
		}
		for action, list := range actions {
			if action != "create" && action != "update" && action != "delete" {
				return nil, db.ErrInvalid
			}
			items, ok := list.([]any)
			if !ok {
				return nil, db.ErrInvalid
			}
			child, err := resolveCollection(r, relation.Target, action)
			if err != nil {
				return nil, err
			}
			for _, rawItem := range items {
				data := map[string]any{}
				childID := 0
				if action == "create" {
					data, ok = rawItem.(map[string]any)
				} else if action == "update" {
					item, valid := rawItem.(map[string]any)
					ok = valid
					if ok {
						childID, _ = strconv.Atoi(fmt.Sprint(item["id"]))
						data, ok = item["values"].(map[string]any)
					}
				} else {
					childID, _ = strconv.Atoi(fmt.Sprint(rawItem))
					ok = childID > 0
				}
				if !ok {
					return nil, db.ErrInvalid
				}
				if action == "create" {
					if _, supplied := data[relation.TargetColumn]; supplied {
						return nil, db.ErrInvalid
					}
					data[relation.TargetColumn] = row[relation.Column]
				} else {
					if childID < 1 {
						return nil, db.ErrInvalid
					}
					ownerColumn, owner := ownerScope(child)
					existing, err := db.LockRecord(child.Context(), tx, relation.Target, action, childID, ownerColumn, owner)
					if err != nil {
						return nil, err
					}
					if fmt.Sprint(existing[relation.TargetColumn]) != fmt.Sprint(row[relation.Column]) {
						return nil, db.ErrForbidden
					}
					if _, supplied := data[relation.TargetColumn]; supplied {
						return nil, db.ErrInvalid
					}
				}
				if _, err = m.apply(tx, child, action, childID, data, depth+1); err != nil {
					return nil, err
				}
			}
		}
	}
	return row, nil
}
func safeIdentifier(value string) string { return `"` + strings.ReplaceAll(value, `"`, `""`) + `"` }

func materializeDefaults(values map[string]any) error {
	raw, exists := values["$defaults"]
	if !exists {
		return nil
	}
	names, ok := raw.([]any)
	if !ok {
		return db.ErrInvalid
	}
	delete(values, "$defaults")
	for _, raw := range names {
		column, ok := raw.(string)
		if !ok || column == "id" {
			return db.ErrInvalid
		}
		if _, duplicate := values[column]; duplicate {
			return db.ErrInvalid
		}
		values[column] = db.DefaultValue{}
	}
	return nil
}

// Connections mutate junction records through the same hooks and policies as CRUD.
func (m *mutation) applyLinks(tx *sql.Tx, r *http.Request, rel db.Relationship, parent map[string]any, raw any, depth int) error {
	actions, ok := raw.(map[string]any)
	if !ok {
		return db.ErrInvalid
	}
	for action, value := range actions {
		if action != "connect" && action != "disconnect" {
			return fmt.Errorf("%w: junction accepts connect/disconnect arrays", db.ErrInvalid)
		}
		ids, ok := value.([]any)
		if !ok || len(ids) > 100 {
			return db.ErrInvalid
		}
		operation := "create"
		if action == "disconnect" {
			operation = "delete"
		}
		junction, err := resolveCollection(r, rel.Through, operation)
		if err != nil {
			return err
		}
		target, err := resolveCollection(r, rel.Target, "read")
		if err != nil {
			return err
		}
		hidden, err := queryHiddenFields(target)
		if err != nil || hidden[rel.TargetColumn] {
			return db.ErrForbidden
		}
		for _, rawID := range ids {
			id, err := strconv.Atoi(fmt.Sprint(rawID))
			if err != nil || id < 1 {
				return db.ErrInvalid
			}
			ownerColumn, owner := ownerScope(target)
			record, err := db.LockRecord(target.Context(), tx, rel.Target, "read", id, ownerColumn, owner)
			if err != nil {
				return err
			}
			values := map[string]any{rel.ThroughSource: parent[rel.Column], rel.ThroughTarget: record[rel.TargetColumn]}
			junctionID := 0
			if action == "disconnect" {
				args := []any{parent[rel.Column], record[rel.TargetColumn]}
				scope := db.ScopePredicate(junction.Context(), "delete", &args)
				ownerColumn, owner := ownerScope(junction)
				if ownerColumn != "" {
					args = append(args, owner)
					scope += " AND " + safeIdentifier(ownerColumn) + fmt.Sprintf("=$%d", len(args))
				}
				err = tx.QueryRowContext(r.Context(), "SELECT id FROM "+safeIdentifier(rel.Through)+" AS __cyan_row WHERE "+safeIdentifier(rel.ThroughSource)+"=$1 AND "+safeIdentifier(rel.ThroughTarget)+"=$2 AND "+scope+" FOR UPDATE", args...).Scan(&junctionID)
				if err != nil {
					return db.ErrNotFound
				}
				values = map[string]any{}
			}
			if _, err = m.apply(tx, junction, operation, junctionID, values, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}
