package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
)

func conditionValue(value any, user string) any {
	switch v := value.(type) {
	case string:
		if v == "$auth.id" {
			return user
		}
		return v
	case map[string]any:
		r := map[string]any{}
		for k, x := range v {
			r[k] = conditionValue(x, user)
		}
		return r
	case []any:
		r := []any{}
		for _, x := range v {
			r = append(r, conditionValue(x, user))
		}
		return r
	default:
		return v
	}
}
func validateCondition(specs map[string]fieldSpec, condition map[string]any) error {
	if len(condition) == 0 {
		return nil
	}
	raw, err := json.Marshal(condition)
	if err != nil || len(raw) > 16384 {
		return ErrInvalid
	}
	budget := 100
	_, err = filterSQL(conditionValue(condition, "00000000-0000-4000-8000-000000000001"), specs, nil, func(any) string { return "$1" }, 0, &budget)
	return err
}
func conditionNeedsUser(node any) bool {
	switch v := node.(type) {
	case string:
		return v == "$auth.id"
	case map[string]any:
		for _, x := range v {
			if conditionNeedsUser(x) {
				return true
			}
		}
	case []any:
		for _, x := range v {
			if conditionNeedsUser(x) {
				return true
			}
		}
	}
	return false
}
func policyCondition(condition map[string]any, user string, args *[]any, actual map[string]fieldSpec) string {
	if user == "" && conditionNeedsUser(condition) {
		return "FALSE"
	}
	if len(condition) == 0 {
		return "TRUE"
	}
	specs := map[string]fieldSpec{} // Types are validated on save; use actual scalar types inferred below.
	var collect func(any)
	collect = func(node any) {
		switch v := node.(type) {
		case map[string]any:
			for k, x := range v {
				if k == "$and" || k == "$or" {
					collect(x)
					continue
				}
				ops, ok := x.(map[string]any)
				if !ok {
					continue
				}
				kind := "text"
				for op, value := range ops {
					if op == "in" || op == "not_in" {
						if a, ok := value.([]any); ok && len(a) > 0 {
							value = a[0]
						}
					}
					switch value.(type) {
					case bool:
						kind = "boolean"
					case float64, json.Number, int, int64:
						kind = "numeric"
					}
				}
				specs[k] = fieldSpec{name: k, kind: kind, nullable: true}
			}
		case []any:
			for _, x := range v {
				collect(x)
			}
		}
	}
	collect(condition)
	if actual != nil {
		specs = actual
	}
	budget := 100
	initial := len(*args)
	sql, err := filterSQL(conditionValue(condition, user), specs, nil, func(v any) string { *args = append(*args, v); return fmt.Sprintf("$%d", len(*args)) }, 0, &budget)
	if err != nil {
		*args = (*args)[:initial]
		return "FALSE"
	}
	return sql
}

// Rename filter field keys while leaving literal JSON values untouched. A drop
// is blocked until the administrator removes the dependent access condition.
func conditionColumnTx(tx *sql.Tx, table, oldName, newName string) error {
	rows, err := tx.Query("SELECT role_id,operation,condition FROM cyan_policies WHERE table_name=$1", table)
	if err != nil {
		return err
	}
	type change struct {
		role, op string
		raw      []byte
	}
	changes := []change{}
	var rewrite func(map[string]any) bool
	rewrite = func(node map[string]any) bool {
		found := false
		for k, v := range node {
			if k == "$and" || k == "$or" {
				if list, ok := v.([]any); ok {
					for _, item := range list {
						if child, ok := item.(map[string]any); ok {
							found = rewrite(child) || found
						}
					}
				}
				continue
			}
			if k == oldName {
				found = true
				if newName != "" {
					delete(node, k)
					node[newName] = v
				}
			}
		}
		return found
	}
	for rows.Next() {
		var c change
		var raw []byte
		if err = rows.Scan(&c.role, &c.op, &raw); err != nil {
			rows.Close()
			return err
		}
		var node map[string]any
		if err = json.Unmarshal(raw, &node); err != nil {
			rows.Close()
			return err
		}
		if rewrite(node) {
			if newName == "" {
				rows.Close()
				return fmt.Errorf("%w: remove access conditions referencing this column first", ErrInvalid)
			}
			c.raw, _ = json.Marshal(node)
			changes = append(changes, c)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, c := range changes {
		if _, err = tx.Exec("UPDATE cyan_policies SET condition=$1 WHERE table_name=$2 AND role_id=$3 AND operation=$4", string(c.raw), table, c.role, c.op); err != nil {
			return err
		}
	}
	return nil
}
