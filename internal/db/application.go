package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/hooks"
	"strings"
	"time"
)

func AttachAudit(tx *sql.Tx, table string) error {
	if isInternalTable(table) {
		return nil
	}
	if err := validateIdentifier(table); err != nil {
		return err
	}
	var kind string
	if err := tx.QueryRow(`SELECT t.typname FROM pg_attribute a JOIN pg_type t ON t.oid=a.atttypid WHERE a.attrelid=to_regclass($1) AND a.attname='id' AND NOT a.attisdropped`, "public."+quote(table)).Scan(&kind); err != nil {
		return err
	}
	if kind != "int2" && kind != "int4" && kind != "int8" {
		return nil
	}
	var installed bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pg_trigger WHERE tgrelid=to_regclass($1) AND tgname='cyan_record_audit')", "public."+quote(table)).Scan(&installed); err != nil {
		return err
	}
	if !installed {
		if _, err := tx.Exec("CREATE TRIGGER cyan_record_audit AFTER INSERT OR UPDATE OR DELETE ON " + tableSQL(table) + " FOR EACH ROW EXECUTE FUNCTION cyan_record_event()"); err != nil {
			return err
		}
	}
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pg_trigger WHERE tgrelid=to_regclass($1) AND tgname='cyan_record_files_cleanup')", "public."+quote(table)).Scan(&installed); err != nil {
		return err
	}
	if !installed {
		_, err := tx.Exec("CREATE TRIGGER cyan_record_files_cleanup AFTER DELETE ON " + tableSQL(table) + " FOR EACH ROW EXECUTE FUNCTION cyan_cleanup_record_files()")
		return err
	}
	return nil
}
func EnsureApplicationTables(ctx context.Context) error {
	tables, err := GetTables()
	if err != nil {
		return err
	}
	tx, err := TransactionPool().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range tables {
		if ok, _ := TableHasColumn(table, "id"); ok {
			if err = AttachAudit(tx, table); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// BeginRecords allows independent writers concurrently and excludes schema edits.
func BeginRecords(ctx context.Context) (*sql.Tx, error) { return beginApplication(ctx, true) }

// BeginMetadata serializes administrative policy/audit changes with mutations.
func BeginMetadata(ctx context.Context) (*sql.Tx, error) { return beginApplication(ctx, false) }
func beginApplication(ctx context.Context, shared bool) (*sql.Tx, error) {
	tx, err := TransactionPool().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "SET LOCAL statement_timeout='10s'; SET LOCAL lock_timeout='5s'"); err != nil {
		tx.Rollback()
		return nil, err
	}
	lock := "pg_advisory_xact_lock"
	if shared {
		lock += "_shared"
	}
	actor := CurrentScope(ctx).Actor
	if actor == "" {
		actor = "anonymous"
	}
	if _, err = tx.ExecContext(ctx, "SELECT "+lock+"(851972026),set_config('cyan.actor',$1,true)", actor); err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

// MutateRecord is the shared transactional path for generated single, bulk,
// nested and audit-recovery operations. API handlers authorize each collection.
type DefaultValue struct{}

func MutateRecord(ctx context.Context, tx *sql.Tx, table, operation string, id int, values map[string]any, ownerColumn string, owner any, allowEmpty ...bool) (map[string]any, []string, hooks.Event, error) {
	if raw, exists := values["$defaults"]; exists {
		names, ok := raw.([]any)
		if !ok {
			return nil, nil, hooks.Event{}, ErrInvalid
		}
		delete(values, "$defaults")
		for _, rawName := range names {
			name, ok := rawName.(string)
			if !ok || name == "id" {
				return nil, nil, hooks.Event{}, ErrInvalid
			}
			if _, duplicate := values[name]; duplicate {
				return nil, nil, hooks.Event{}, ErrInvalid
			}
			values[name] = DefaultValue{}
		}
	}
	e := hooks.Event{Context: context.WithoutCancel(ctx), ScriptDepth: hooks.Depth(ctx), Collection: table, Operation: operation, ID: id, Actor: CurrentScope(ctx).Actor, Values: values}
	fail := func(err error) (map[string]any, []string, hooks.Event, error) { return nil, nil, e, err }
	if err := writableTable(table); err != nil {
		return fail(err)
	}
	if operation != "create" {
		var err error
		e.Before, err = LockRecord(ctx, tx, table, operation, id, ownerColumn, owner)
		if err != nil {
			return fail(err)
		}
	}
	if operation == "read" {
		if err := hooks.RunBefore(ctx, tx, &e); err != nil {
			return fail(fmt.Errorf("%w: %v", ErrInvalid, err))
		}
		e.After = e.Before
		return e.Before, nil, e, nil
	}
	if err := hooks.RunBefore(ctx, tx, &e); err != nil {
		return fail(fmt.Errorf("%w: %v", ErrInvalid, err))
	}
	values = e.Values
	if operation == "create" || operation == "update" {
		if !(operation == "update" && len(values) == 0 && len(allowEmpty) > 0 && allowEmpty[0]) {
			if err := ValidateValues(table, values, operation == "create"); err != nil {
				return fail(err)
			}
		}
		if err := ValidateRules(table, values); err != nil {
			return fail(err)
		}
	}
	keys := []string{}
	args := []any{}
	query := ""
	switch operation {
	case "create":
		columns := []string{}
		params := []string{}
		names := []string{}
		for name := range values {
			names = append(names, name)
		}
		sortStrings(names)
		for _, name := range names {
			columns = append(columns, quote(name))
			if _, useDefault := values[name].(DefaultValue); useDefault {
				params = append(params, "DEFAULT")
			} else {
				args = append(args, values[name])
				params = append(params, fmt.Sprintf("$%d", len(args)))
			}
		}
		if id > 0 {
			columns = append(columns, "id")
			args = append(args, id)
			params = append(params, fmt.Sprintf("$%d", len(args)))
		}
		query = "INSERT INTO " + tableSQL(table) + " DEFAULT VALUES RETURNING *"
		if len(columns) > 0 {
			query = "INSERT INTO " + tableSQL(table) + " (" + strings.Join(columns, ",") + ") VALUES (" + strings.Join(params, ",") + ") RETURNING *"
		}
	case "update":
		updates := []string{}
		for name, value := range values {
			if _, useDefault := value.(DefaultValue); useDefault {
				updates = append(updates, quote(name)+"=DEFAULT")
			} else {
				args = append(args, value)
				updates = append(updates, quote(name)+fmt.Sprintf("=$%d", len(args)))
			}
		}
		if len(updates) == 0 {
			updates = append(updates, "id=id")
		}
		args = append(args, id)
		query = "UPDATE " + tableSQL(table) + " SET " + strings.Join(updates, ",") + fmt.Sprintf(" WHERE id=$%d RETURNING *", len(args))
	case "delete":
		fileRows, err := tx.QueryContext(ctx, "SELECT storage_key FROM file_objects WHERE table_name=$1 AND record_id=$2", table, id)
		if err != nil {
			return fail(err)
		}
		for fileRows.Next() {
			var key string
			if err = fileRows.Scan(&key); err != nil {
				fileRows.Close()
				return fail(err)
			}
			keys = append(keys, key)
		}
		err = fileRows.Err()
		fileRows.Close()
		if err != nil {
			return fail(err)
		}
		query = "DELETE FROM " + tableSQL(table) + " WHERE id=$1 RETURNING *"
		args = []any{id}
	default:
		return fail(ErrInvalid)
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return fail(err)
	}
	items, err := scanRows(rows)
	rows.Close()
	if err != nil {
		return fail(err)
	}
	if len(items) != 1 {
		return fail(ErrNotFound)
	}
	row := items[0]
	if operation != "delete" {
		if err = ValidateRules(table, row); err != nil {
			return fail(err)
		}
	}
	e.ID = intNumber(row["id"])
	if operation == "create" || operation == "update" {
		if err = CheckWriteScope(ctx, tx, table, row, operation); err != nil {
			return fail(err)
		}
	}
	if operation == "delete" {
		rows, err = tx.QueryContext(ctx, "DELETE FROM file_objects WHERE table_name=$1 AND record_id=$2 RETURNING storage_key", table, id)
		if err != nil {
			return fail(err)
		}
		for rows.Next() {
			var key string
			if err = rows.Scan(&key); err != nil {
				rows.Close()
				return fail(err)
			}
			keys = append(keys, key)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return fail(err)
		}
	} else {
		e.After = row
	}
	return row, keys, e, nil
}
func intNumber(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case json.Number:
		n, _ := x.Int64()
		return int(n)
	}
	return 0
}
func sortStrings(v []string) {
	for i := 1; i < len(v); i++ {
		for j := i; j > 0 && v[j] < v[j-1]; j-- {
			v[j], v[j-1] = v[j-1], v[j]
		}
	}
}
func AfterCommit(events []hooks.Event) {
	for _, e := range events {
		parent := e.Context
		if parent == nil {
			parent = context.Background()
		}
		ctx, cancel := context.WithTimeout(hooks.WithDepth(context.WithoutCancel(parent), e.ScriptDepth), 5*time.Second)
		hooks.RunAfter(ctx, e)
		cancel()
		AfterCommit(e.Children)
	}
}

// LockRecord authorizes the existing row before any nested side effects run.
func LockRecord(ctx context.Context, tx *sql.Tx, table, operation string, id int, ownerColumn string, owner any) (map[string]any, error) {
	if err := writableTable(table); err != nil {
		return nil, err
	}
	args := []any{id}
	condition := ScopePredicate(ctx, operation, &args)
	if ownerColumn != "" {
		if err := validateIdentifier(ownerColumn); err != nil {
			return nil, err
		}
		args = append(args, owner)
		condition += " AND " + quote(ownerColumn) + fmt.Sprintf("=$%d", len(args))
	}
	lock := " FOR UPDATE"
	if operation == "read" {
		lock = ""
	}
	rows, err := tx.QueryContext(ctx, "SELECT * FROM "+tableSQL(table)+" AS __cyan_row WHERE id=$1 AND "+condition+lock, args...)
	if err != nil {
		return nil, err
	}
	items, err := scanRows(rows)
	rows.Close()
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, ErrNotFound
	}
	return items[0], nil
}
