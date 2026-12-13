package handlers

import (
	"context"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"net/http"
	"time"
)

func UpsertHandler(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Conflict []string       `json:"on_conflict"`
		Values   map[string]any `json:"values"`
	}
	if !httpx.ReadJSON(w, r, &body) {
		return
	}
	if body.Values == nil {
		body.Values = map[string]any{}
	}
	table := r.PathValue("collection")
	if err := db.UniqueConflict(table, body.Conflict); err != nil {
		handleError(w, err)
		return
	}
	// Both grants are required, avoiding a unique-key existence oracle for callers
	// who may create but cannot update the matching record.
	create, err := resolveCollection(r, table, "create")
	if err != nil {
		handleError(w, err)
		return
	}
	update, err := resolveCollection(r, table, "update")
	if err != nil {
		handleError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := db.BeginRecords(ctx)
	if err != nil {
		handleError(w, err)
		return
	}
	defer tx.Rollback()
	lookup := map[string]any{}
	for k, v := range body.Values {
		lookup[k] = v
	}
	if err = protectOwnership(create, lookup, true); err != nil {
		handleError(w, err)
		return
	}
	if err = writeFields(create, lookup, true); err != nil {
		handleError(w, err)
		return
	}
	id, err := db.LockConflict(ctx, tx, table, body.Conflict, lookup)
	if err != nil {
		handleError(w, err)
		return
	}
	operation := "create"
	target := create
	if id > 0 {
		operation = "update"
		target = update
		protected := map[string]bool{}
		access := accessFromContext(update.Context())
		if access.OwnerColumn != "" {
			protected[access.OwnerColumn] = true
		}
		for _, p := range access.Policies {
			if p.Mode == "owner" || p.Mode == "member" {
				protected[p.Column] = true
			}
		}
		for _, column := range body.Conflict {
			if protected[column] {
				delete(body.Values, column)
			}
		}
	}
	deadline, _ := ctx.Deadline()
	targetContext, stopTarget := context.WithDeadline(target.Context(), deadline)
	defer stopTarget()
	state := &mutation{}
	row, err := state.apply(tx, target.WithContext(targetContext), operation, id, body.Values, 0)
	if err != nil {
		handleError(w, err)
		return
	}
	if err = db.CheckWriteScope(create.Context(), tx, table, row, "create"); err != nil {
		handleError(w, err)
		return
	}
	if err = db.CheckWriteScope(update.Context(), tx, table, row, "update"); err != nil {
		handleError(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		handleError(w, err)
		return
	}
	removeStoredFiles(r, state.keys)
	db.AfterCommit(state.events)
	httpx.WriteJSON(w, 200, map[string]any{"id": row["id"], "created": id == 0, "message": "record upserted"})
}
func KeyedHandler(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key       map[string]any `json:"key"`
		Values    map[string]any `json:"values"`
		Operation string         `json:"operation"`
	}
	if !httpx.ReadJSON(w, r, &body) {
		return
	}
	if body.Operation != "read" && body.Operation != "update" && body.Operation != "delete" {
		handleError(w, db.ErrInvalid)
		return
	}
	target, err := resolveCollection(r, r.PathValue("collection"), body.Operation)
	if err != nil {
		handleError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(target.Context(), 10*time.Second)
	defer cancel()
	target = target.WithContext(ctx)
	tx, err := db.BeginRecords(ctx)
	if err != nil {
		handleError(w, err)
		return
	}
	defer tx.Rollback()
	id, err := db.ResolveKey(ctx, tx, r.PathValue("collection"), body.Key)
	if err != nil {
		handleError(w, err)
		return
	}
	state := &mutation{}
	row, err := state.apply(tx, target, body.Operation, id, body.Values, 0)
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
	if body.Operation == "read" {
		if err = readFields(target, []map[string]any{row}); err != nil {
			handleError(w, err)
			return
		}
		sanitizeRow(r.PathValue("collection"), row)
		httpx.WriteJSON(w, 200, row)
	} else {
		httpx.WriteJSON(w, 200, map[string]any{"id": row["id"], "message": "record " + body.Operation + "d"})
	}
}
