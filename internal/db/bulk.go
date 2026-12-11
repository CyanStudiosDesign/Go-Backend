package db

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type BulkItem struct {
	ID     int            `json:"id,omitempty"`
	Values map[string]any `json:"values,omitempty"`
}

func Bulk(ctx context.Context, table, operation string, items []BulkItem, ownerColumn string, owner any) ([]map[string]any, []string, error) {
	if err := writableTable(table); err != nil {
		return nil, nil, err
	}
	if len(items) < 1 || len(items) > 100 {
		return nil, nil, fmt.Errorf("%w: bulk accepts 1–100 items", ErrInvalid)
	}
	switch operation {
	case "create", "read", "update", "delete":
	default:
		return nil, nil, ErrInvalid
	}
	seen := map[int]bool{}
	for _, item := range items {
		if operation == "create" {
			if item.ID != 0 {
				return nil, nil, ErrInvalid
			}
		} else {
			if item.ID < 1 || seen[item.ID] {
				return nil, nil, ErrInvalid
			}
			seen[item.ID] = true
		}
		if operation == "create" || operation == "update" {
			if err := ValidateValues(table, item.Values, operation == "create"); err != nil {
				return nil, nil, err
			}
		} else if len(item.Values) > 0 {
			return nil, nil, ErrInvalid
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(851972026)"); err != nil {
		return nil, nil, err
	}
	result := []map[string]any{}
	keys := []string{}
	// Lock in ID order to avoid cross-batch deadlocks.
	if operation != "create" {
		ids := []int{}
		for id := range seen {
			ids = append(ids, id)
		}
		sortInts(ids)
		for _, id := range ids {
			args := []any{id}
			where := "id=$1"
			if ownerColumn != "" {
				if err = validateIdentifier(ownerColumn); err != nil {
					return nil, nil, err
				}
				where += " AND " + quote(ownerColumn) + "=$2"
				args = append(args, owner)
			}
			var found int
			if err = tx.QueryRowContext(ctx, "SELECT id FROM "+tableSQL(table)+" WHERE "+where+" FOR UPDATE", args...).Scan(&found); err != nil {
				return nil, nil, ErrNotFound
			}
		}
	}
	for _, item := range items {
		switch operation {
		case "create":
			cols := []string{}
			params := []string{}
			args := []any{}
			for key, value := range item.Values {
				if key == "id" {
					return nil, nil, ErrInvalid
				}
				cols = append(cols, quote(key))
				args = append(args, value)
				params = append(params, fmt.Sprintf("$%d", len(args)))
			}
			query := "INSERT INTO " + tableSQL(table) + " DEFAULT VALUES RETURNING id"
			if len(cols) > 0 {
				query = "INSERT INTO " + tableSQL(table) + " (" + strings.Join(cols, ",") + ") VALUES (" + strings.Join(params, ",") + ") RETURNING id"
			}
			var id int
			if err = tx.QueryRowContext(ctx, query, args...).Scan(&id); err != nil {
				return nil, nil, err
			}
			result = append(result, map[string]any{"id": id})
		case "read":
			rows, e := tx.QueryContext(ctx, "SELECT * FROM "+tableSQL(table)+" WHERE id=$1", item.ID)
			if e != nil {
				return nil, nil, e
			}
			data, e := scanRows(rows)
			rows.Close()
			if e != nil {
				return nil, nil, e
			}
			result = append(result, data[0])
		case "update":
			updates := []string{}
			args := []any{}
			for key, value := range item.Values {
				if key == "id" {
					return nil, nil, ErrInvalid
				}
				args = append(args, value)
				updates = append(updates, fmt.Sprintf("%s=$%d", quote(key), len(args)))
			}
			args = append(args, item.ID)
			if _, err = tx.ExecContext(ctx, "UPDATE "+tableSQL(table)+" SET "+strings.Join(updates, ",")+fmt.Sprintf(" WHERE id=$%d", len(args)), args...); err != nil {
				return nil, nil, err
			}
			result = append(result, map[string]any{"id": item.ID})
		case "delete":
			if _, err = tx.ExecContext(ctx, "DELETE FROM "+tableSQL(table)+" WHERE id=$1", item.ID); err != nil {
				return nil, nil, err
			}
			rows, e := tx.QueryContext(ctx, "DELETE FROM file_objects WHERE table_name=$1 AND record_id=$2 RETURNING storage_key", table, item.ID)
			if e != nil {
				return nil, nil, e
			}
			for rows.Next() {
				var key string
				if e = rows.Scan(&key); e != nil {
					rows.Close()
					return nil, nil, e
				}
				keys = append(keys, key)
			}
			e = rows.Err()
			rows.Close()
			if e != nil {
				return nil, nil, e
			}
			result = append(result, map[string]any{"id": item.ID})
		}
	}
	return result, keys, tx.Commit()
}
func sortInts(items []int) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j] < items[j-1]; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}
