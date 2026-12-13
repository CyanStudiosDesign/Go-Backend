package db

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/hooks"
	"time"
)

type BulkItem struct {
	ID     int            `json:"id,omitempty"`
	Values map[string]any `json:"values,omitempty"`
}

func Bulk(ctx context.Context, table, operation string, items []BulkItem, ownerColumn string, owner any) ([]map[string]any, []string, error) {
	if len(items) < 1 || len(items) > 100 {
		return nil, nil, fmt.Errorf("%w: bulk accepts 1–100 items", ErrInvalid)
	}
	if operation != "create" && operation != "read" && operation != "update" && operation != "delete" {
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
		if (operation == "read" || operation == "delete") && len(item.Values) > 0 {
			return nil, nil, ErrInvalid
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var tx *sql.Tx
	var err error
	if operation == "read" {
		tx, err = TransactionPool().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	} else {
		tx, err = BeginRecords(ctx)
	}
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	// Acquire batch locks in key order; preserve the requested result ordering.
	if operation != "create" {
		ids := []int{}
		for _, item := range items {
			ids = append(ids, item.ID)
		}
		sortInts(ids)
		for _, id := range ids {
			if _, err = LockRecord(ctx, tx, table, operation, id, ownerColumn, owner); err != nil {
				return nil, nil, err
			}
		}
	}
	result := []map[string]any{}
	keys := []string{}
	events := []hooks.Event{}
	for _, item := range items {
		values := item.Values
		if values == nil {
			values = map[string]any{}
		}
		row, removed, event, err := MutateRecord(ctx, tx, table, operation, item.ID, values, ownerColumn, owner)
		if err != nil {
			return nil, nil, err
		}
		if operation == "read" {
			events = append(events, event)
			result = append(result, row)
		} else {
			result = append(result, map[string]any{"id": row["id"]})
			events = append(events, event)
		}
		keys = append(keys, removed...)
	}
	if err = tx.Commit(); err != nil {
		return nil, nil, err
	}
	AfterCommit(events)
	return result, keys, nil
}
func sortInts(items []int) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j] < items[j-1]; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}
