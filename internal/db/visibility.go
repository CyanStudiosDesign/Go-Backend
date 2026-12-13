package db

import (
	"context"
	"encoding/json"
	"fmt"
)

// SnapshotVisible evaluates current policies against a committed before/after
// image. No client-supplied SQL or stale permission decisions are reused.
func SnapshotVisible(ctx context.Context, table string, row map[string]any, ownerColumn string, owner any) (bool, error) {
	if len(row) == 0 {
		return false, nil
	}
	if err := writableTable(table); err != nil {
		return false, err
	}
	raw, err := json.Marshal(row)
	if err != nil {
		return false, err
	}
	args := []any{string(raw)}
	predicate := ScopePredicate(ctx, "read", &args)
	if ownerColumn != "" {
		if err = validateIdentifier(ownerColumn); err != nil {
			return false, err
		}
		args = append(args, owner)
		predicate += " AND " + quote(ownerColumn) + fmt.Sprintf("=$%d", len(args))
	}
	var visible bool
	err = db.QueryRowContext(ctx, "SELECT COALESCE(("+predicate+"),false) FROM jsonb_populate_record(NULL::"+tableSQL(table)+",$1::jsonb) AS __cyan_row", args...).Scan(&visible)
	return visible, err
}
