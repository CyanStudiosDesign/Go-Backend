package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/lib/pq"
	"sort"
	"strings"
)

func PrimaryKey(table string) ([]string, error) {
	if err := writableTable(table); err != nil {
		return nil, err
	}
	var keys []string
	err := db.QueryRow(`SELECT array_agg(a.attname ORDER BY k.ordinality) FROM pg_constraint c CROSS JOIN LATERAL unnest(c.conkey) WITH ORDINALITY k(num,ordinality) JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=k.num WHERE c.conrelid=to_regclass($1) AND c.contype='p'`, "public."+quote(table)).Scan(pq.Array(&keys))
	return keys, err
}
func SetPrimaryKey(table string, columns []string) error {
	if err := writableTable(table); err != nil {
		return err
	}
	tx, err := schemaTx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = setPrimaryKeyTx(tx, table, columns); err != nil {
		return err
	}
	return tx.Commit()
}
func setPrimaryKeyTx(tx *sql.Tx, table string, columns []string) error {
	names, err := identifiers(columns)
	if err != nil {
		return err
	}
	var current string
	var currentKeys []string
	err = tx.QueryRow(`SELECT c.conname,array_agg(a.attname ORDER BY k.ordinality) FROM pg_constraint c CROSS JOIN LATERAL unnest(c.conkey) WITH ORDINALITY k(num,ordinality) JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=k.num WHERE c.conrelid=to_regclass($1) AND c.contype='p' GROUP BY c.conname`, "public."+quote(table)).Scan(&current, pq.Array(&currentKeys))
	if err != nil {
		return err
	}
	if strings.Join(columns, ",") == strings.Join(currentKeys, ",") {
		return nil
	}
	for _, column := range columns {
		var valid bool
		err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM information_schema.columns c WHERE c.table_schema='public' AND c.table_name=$1 AND c.column_name=$2 AND c.data_type IN ('smallint','integer','bigint','uuid','text','character varying') AND NOT EXISTS(SELECT 1 FROM file_fields f WHERE f.table_name=$1 AND f.column_name=$2))`, table, column).Scan(&valid)
		if err != nil {
			return err
		}
		if !valid {
			return fmt.Errorf("%w: primary keys require integer, UUID or text columns", ErrInvalid)
		}
	}
	// Preserve references transactionally while changing the referenced key's index.
	rows, err := tx.Query(`SELECT s.relname,c.conname,pg_get_constraintdef(c.oid) FROM pg_constraint c JOIN pg_class s ON s.oid=c.conrelid JOIN pg_namespace n ON n.oid=s.relnamespace WHERE c.contype='f' AND c.confrelid=to_regclass($1) AND n.nspname='public'`, "public."+quote(table))
	if err != nil {
		return err
	}
	type fk struct{ table, name, definition string }
	refs := []fk{}
	for rows.Next() {
		var f fk
		if err = rows.Scan(&f.table, &f.name, &f.definition); err != nil {
			rows.Close()
			return err
		}
		refs = append(refs, f)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, f := range refs {
		if _, err = tx.Exec("ALTER TABLE " + tableSQL(f.table) + " DROP CONSTRAINT " + quote(f.name)); err != nil {
			return err
		}
	}
	// id remains a stable internal locator for existing clients, files and history.
	_, err = tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS " + quote(fmt.Sprintf("cyan_locator_%x", sha256.Sum256([]byte(table)))[:45]) + " ON " + tableSQL(table) + " (id)")
	if err != nil {
		return err
	}
	if _, err = tx.Exec("ALTER TABLE " + tableSQL(table) + " DROP CONSTRAINT " + quote(current) + ", ADD PRIMARY KEY (" + names + ")"); err != nil {
		return err
	}
	// Previous non-id primary keys may still be foreign-key targets.
	if _, err = tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS " + quote(fmt.Sprintf("cyan_key_%x", sha256.Sum256([]byte(table+strings.Join(currentKeys, ","))))[:45]) + " ON " + tableSQL(table) + " (" + mustIdentifiers(currentKeys) + ")"); err != nil {
		return err
	}
	for _, f := range refs {
		if _, err = tx.Exec("ALTER TABLE " + tableSQL(f.table) + " ADD CONSTRAINT " + quote(f.name) + " " + f.definition); err != nil {
			return err
		}
	}
	return nil
}
func mustIdentifiers(names []string) string { s, _ := identifiers(names); return s }

// ResolveKey accepts exactly the declared primary-key fields, never an arbitrary
// client-provided SQL predicate. Authorization is applied by the normal record path.
func ResolveKey(ctx context.Context, tx *sql.Tx, table string, key map[string]any) (int, error) {
	keys, err := PrimaryKey(table)
	if err != nil {
		return 0, err
	}
	if len(key) != len(keys) || len(keys) == 0 {
		return 0, ErrInvalid
	}
	specs, err := fields(table)
	if err != nil {
		return 0, err
	}
	args := []any{}
	where := []string{}
	for _, name := range keys {
		raw, ok := key[name]
		if !ok || raw == nil {
			return 0, ErrInvalid
		}
		value, err := checkedValue(specs[name], raw)
		if err != nil {
			return 0, err
		}
		args = append(args, value)
		where = append(where, quote(name)+fmt.Sprintf("=$%d", len(args)))
	}
	var id int
	err = tx.QueryRowContext(ctx, "SELECT id FROM "+tableSQL(table)+" WHERE "+strings.Join(where, " AND "), args...).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, ErrNotFound
	}
	return id, err
}
func UniqueConflict(table string, columns []string) error {
	if _, err := identifiers(columns); err != nil {
		return err
	}
	constraints, err := GetConstraints(table)
	if err != nil {
		return err
	}
	wanted := append([]string{}, columns...)
	sort.Strings(wanted)
	for _, c := range constraints {
		if c.Kind != "unique" && c.Kind != "primary_key" {
			continue
		}
		got := append([]string{}, c.Columns...)
		sort.Strings(got)
		if strings.Join(got, ",") == strings.Join(wanted, ",") {
			return nil
		}
	}
	indexes, err := GetIndexes(table)
	if err != nil {
		return err
	}
	for _, index := range indexes {
		if !index.Unique || strings.Contains(strings.ToUpper(index.Definition), " WHERE ") {
			continue
		}
		got := append([]string{}, index.Columns...)
		sort.Strings(got)
		if strings.Join(got, ",") == strings.Join(wanted, ",") {
			return nil
		}
	}
	return fmt.Errorf("%w: conflict columns must match a unique index or primary-key constraint", ErrInvalid)
}
func LockConflict(ctx context.Context, tx *sql.Tx, table string, columns []string, values map[string]any) (int, error) {
	specs, err := fields(table)
	if err != nil {
		return 0, err
	}
	sort.Strings(columns)
	args := []any{}
	where := []string{}
	normalized := map[string]any{}
	for _, name := range columns {
		value, ok := values[name]
		if !ok || value == nil {
			return 0, ErrInvalid
		}
		v, err := checkedValue(specs[name], value)
		if err != nil {
			return 0, err
		}
		if specs[name].kind == "uuid" {
			v = strings.ToLower(v.(string))
		}
		normalized[name] = v
		args = append(args, v)
		where = append(where, quote(name)+fmt.Sprintf("=$%d", len(args)))
	}
	raw, _ := json.Marshal(normalized)
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", table+":"+string(raw)); err != nil {
		return 0, err
	}
	var id int
	err = tx.QueryRowContext(ctx, "SELECT id FROM "+tableSQL(table)+" WHERE "+strings.Join(where, " AND ")+" FOR UPDATE", args...).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return id, err
}
