package db

import (
	"database/sql"
	"fmt"
	"regexp"
	"strings"

	"github.com/lib/pq"
)

type ColumnPatch struct {
	Name        string  `json:"name,omitempty"`
	Type        string  `json:"type,omitempty"`
	Required    *bool   `json:"required,omitempty"`
	Unique      *bool   `json:"unique,omitempty"`
	Default     *string `json:"default,omitempty"`
	DropDefault bool    `json:"drop_default,omitempty"`
}

type Index struct {
	Name       string   `json:"name"`
	Columns    []string `json:"columns"`
	Unique     bool     `json:"unique"`
	Primary    bool     `json:"primary"`
	Constraint bool     `json:"constraint"`
	Definition string   `json:"definition,omitempty"`
}

// Defaults accept literals and a small set of useful built-in expressions,
// never arbitrary SQL. Standard-conforming strings are enforced for DDL.
var defaultPattern = regexp.MustCompile(`(?is)^(NULL|TRUE|FALSE|[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:e[+-]?[0-9]+)?|'(?:[^']|'')*')(?:\s*::\s*([a-z][a-z0-9 ]*(?:\([0-9, ]+\))?))?$`)

func safeDefault(value string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) > 8192 {
		return "", ErrInvalid
	}
	switch strings.ToLower(value) {
	case "now()", "current_timestamp", "current_date", "gen_random_uuid()":
		return value, nil
	}
	match := defaultPattern.FindStringSubmatch(value)
	if match == nil {
		return "", fmt.Errorf("%w: default must be a literal, now(), CURRENT_DATE, CURRENT_TIMESTAMP, or gen_random_uuid()", ErrInvalid)
	}
	if match[2] != "" {
		kind := strings.ToUpper(match[2])
		kind = strings.ReplaceAll(kind, "CHARACTER VARYING", "VARCHAR")
		kind = strings.ReplaceAll(kind, "TIMESTAMP WITH TIME ZONE", "TIMESTAMPTZ")
		kind = strings.ReplaceAll(kind, "TIMESTAMP WITHOUT TIME ZONE", "TIMESTAMP")
		if _, err := safeColumnType(kind); err != nil {
			return "", err
		}
	}
	return value, nil
}

func schemaTx() (*sql.Tx, error) {
	tx, err := TransactionPool().Begin()
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec("SET LOCAL standard_conforming_strings=on; SET LOCAL lock_timeout='5s'; SET LOCAL statement_timeout='60s'"); err == nil {
		_, err = tx.Exec("SELECT pg_advisory_xact_lock(851972026)")
	}
	if err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func writableTable(name string) error {
	if err := validateIdentifier(name); err != nil {
		return err
	}
	if isInternalTable(name) {
		return ErrNotFound
	}
	return nil
}

func RenameTable(oldName, newName string) error {
	if err := writableTable(oldName); err != nil {
		return err
	}
	if err := writableTable(newName); err != nil {
		return err
	}
	if oldName == newName {
		return nil
	}
	tx, err := schemaTx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("ALTER TABLE " + tableSQL(oldName) + " RENAME TO " + quote(newName)); err != nil {
		return err
	}
	for _, table := range []string{"file_fields", "auth_collections", "collection_rules", "collection_sessions", "field_permissions", "managed_constraints", "cyan_policies", "cyan_validations"} {
		if _, err = tx.Exec("UPDATE "+quote(table)+" SET table_name=$1 WHERE table_name=$2", newName, oldName); err != nil {
			return err
		}
	}
	if _, err = tx.Exec("UPDATE cyan_integrations SET collection=$1 WHERE collection=$2", newName, oldName); err != nil {
		return err
	}
	return tx.Commit()
}

func PatchColumn(table, oldName string, patch ColumnPatch) error {
	if err := writableTable(table); err != nil {
		return err
	}
	if err := validateIdentifier(oldName); err != nil {
		return err
	}
	if patch.Name == "" {
		patch.Name = oldName
	}
	if err := validateIdentifier(patch.Name); err != nil {
		return err
	}
	if strings.EqualFold(oldName, "id") || strings.EqualFold(patch.Name, "id") {
		return fmt.Errorf("%w: generated id cannot be changed", ErrInvalid)
	}
	if patch.Default != nil && patch.DropDefault {
		return fmt.Errorf("%w: choose default or drop_default", ErrInvalid)
	}
	if patch.Default != nil {
		if _, err := safeDefault(*patch.Default); err != nil {
			return err
		}
	}
	tx, err := schemaTx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("LOCK TABLE " + tableSQL(table) + " IN ACCESS EXCLUSIVE MODE"); err != nil {
		return err
	}
	var file bool
	if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM file_fields WHERE table_name=$1 AND column_name=$2)", table, oldName).Scan(&file); err != nil {
		return err
	}
	if file && patch.Type != "" && !strings.EqualFold(patch.Type, "FILE") {
		return fmt.Errorf("%w: FILE columns cannot be converted", ErrInvalid)
	}
	if (file || strings.EqualFold(patch.Type, "FILE")) && ((patch.Required != nil && *patch.Required) || patch.Default != nil) {
		return fmt.Errorf("%w: FILE columns must be nullable and have no default", ErrInvalid)
	}
	if patch.Name != oldName {
		if err = conditionColumnTx(tx, table, oldName, patch.Name); err != nil {
			return err
		}
		if _, err = tx.Exec("ALTER TABLE " + tableSQL(table) + " RENAME COLUMN " + quote(oldName) + " TO " + quote(patch.Name)); err != nil {
			return err
		}
		for _, change := range []struct{ table, column string }{{"file_fields", "column_name"}, {"collection_rules", "owner_column"}, {"auth_collections", "identity_column"}, {"field_permissions", "column_name"}, {"field_permissions", "owner_column"}, {"cyan_policies", "column_name"}, {"cyan_validations", "column_name"}} {
			if _, err = tx.Exec("UPDATE "+quote(change.table)+" SET "+quote(change.column)+"=$1 WHERE table_name=$2 AND "+quote(change.column)+"=$3", patch.Name, table, oldName); err != nil {
				return err
			}
		}
	}
	base := "ALTER TABLE " + tableSQL(table) + " ALTER COLUMN " + quote(patch.Name)
	if patch.DropDefault || patch.Default != nil {
		if _, err = tx.Exec(base + " DROP DEFAULT"); err != nil {
			return err
		}
	}
	if patch.Type != "" {
		kind, err := safeColumnType(patch.Type)
		if err != nil {
			return err
		}
		if strings.EqualFold(patch.Type, "FILE") && !file {
			var populated bool
			if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM " + tableSQL(table) + " WHERE " + quote(patch.Name) + " IS NOT NULL)").Scan(&populated); err != nil {
				return err
			}
			if populated {
				return fmt.Errorf("%w: clear existing values before converting to FILE", ErrInvalid)
			}
		}
		if _, err = tx.Exec(base + " TYPE " + kind + " USING " + quote(patch.Name) + "::" + kind); err != nil {
			return err
		}
		if strings.EqualFold(patch.Type, "FILE") && !file {
			if _, err = tx.Exec("INSERT INTO file_fields(table_name,column_name) VALUES($1,$2)", table, patch.Name); err != nil {
				return err
			}
		}
	}
	if patch.Default != nil {
		expression, _ := safeDefault(*patch.Default)
		if _, err = tx.Exec(base + " SET DEFAULT " + expression); err != nil {
			return err
		}
	}
	if patch.Required != nil {
		action := " DROP NOT NULL"
		if *patch.Required {
			action = " SET NOT NULL"
		}
		if _, err = tx.Exec(base + action); err != nil {
			return err
		}
	}
	if patch.Unique != nil {
		rows, err := tx.Query(`SELECT c.conname FROM pg_constraint c JOIN pg_class t ON t.oid=c.conrelid JOIN pg_namespace n ON n.oid=t.relnamespace JOIN pg_attribute a ON a.attrelid=t.oid AND a.attname=$2 WHERE n.nspname='public' AND t.relname=$1 AND c.contype='u' AND c.conkey=ARRAY[a.attnum]`, table, patch.Name)
		if err != nil {
			return err
		}
		names := []string{}
		for rows.Next() {
			var name string
			if err = rows.Scan(&name); err != nil {
				rows.Close()
				return err
			}
			names = append(names, name)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		if *patch.Unique && len(names) == 0 {
			if _, err = tx.Exec("ALTER TABLE " + tableSQL(table) + " ADD UNIQUE (" + quote(patch.Name) + ")"); err != nil {
				return err
			}
		}
		if !*patch.Unique {
			for _, name := range names {
				if _, err = tx.Exec("ALTER TABLE " + tableSQL(table) + " DROP CONSTRAINT " + quote(name)); err != nil {
					return err
				}
			}
		}
	}
	if patch.Name != oldName {
		if _, err = tx.Exec(`UPDATE managed_constraints SET spec=jsonb_set(spec,'{check,column}',to_jsonb($1::text)) WHERE table_name=$2 AND spec->'check'->>'column'=$3`, patch.Name, table, oldName); err != nil {
			return err
		}
	}
	if err = pruneConstraints(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func DeleteColumn(table, column string) ([]string, error) {
	if err := writableTable(table); err != nil {
		return nil, err
	}
	if err := validateIdentifier(column); err != nil {
		return nil, err
	}
	if strings.EqualFold(column, "id") {
		return nil, fmt.Errorf("%w: generated id cannot be deleted", ErrInvalid)
	}
	tx, err := schemaTx()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("LOCK TABLE " + tableSQL(table) + " IN ACCESS EXCLUSIVE MODE"); err != nil {
		return nil, err
	}
	if err = conditionColumnTx(tx, table, column, ""); err != nil {
		return nil, err
	}
	var used bool
	if err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM collection_rules WHERE table_name=$1 AND owner_column=$2 UNION ALL SELECT 1 FROM auth_collections WHERE table_name=$1 AND identity_column=$2 UNION ALL SELECT 1 FROM field_permissions WHERE table_name=$1 AND owner_column=$2 UNION ALL SELECT 1 FROM cyan_policies WHERE table_name=$1 AND column_name=$2)`, table, column).Scan(&used); err != nil {
		return nil, err
	}
	if used {
		return nil, fmt.Errorf("%w: remove ownership/authentication rules referencing this column first", ErrInvalid)
	}
	rows, err := tx.Query("SELECT storage_key FROM file_objects WHERE table_name=$1 AND column_name=$2", table, column)
	if err != nil {
		return nil, err
	}
	keys := []string{}
	for rows.Next() {
		var key string
		if err = rows.Scan(&key); err != nil {
			rows.Close()
			return nil, err
		}
		keys = append(keys, key)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec("ALTER TABLE " + tableSQL(table) + " DROP COLUMN " + quote(column) + " RESTRICT"); err != nil {
		return nil, err
	}
	if _, err = tx.Exec("DELETE FROM file_fields WHERE table_name=$1 AND column_name=$2", table, column); err != nil {
		return nil, err
	}
	if _, err = tx.Exec("DELETE FROM field_permissions WHERE table_name=$1 AND (column_name=$2 OR owner_column=$2)", table, column); err != nil {
		return nil, err
	}
	if _, err = tx.Exec("DELETE FROM cyan_validations WHERE table_name=$1 AND column_name=$2", table, column); err != nil {
		return nil, err
	}
	if err = pruneConstraints(tx); err != nil {
		return nil, err
	}
	return keys, tx.Commit()
}

func GetIndexes(table string) ([]Index, error) {
	if err := writableTable(table); err != nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT i.relname,x.indisunique,x.indisprimary,EXISTS(SELECT 1 FROM pg_constraint c WHERE c.conindid=x.indexrelid),pg_get_indexdef(x.indexrelid),ARRAY(SELECT a.attname::text FROM unnest(x.indkey) WITH ORDINALITY k(attnum,pos) LEFT JOIN pg_attribute a ON a.attrelid=t.oid AND a.attnum=k.attnum ORDER BY k.pos) FROM pg_index x JOIN pg_class t ON t.oid=x.indrelid JOIN pg_namespace n ON n.oid=t.relnamespace JOIN pg_class i ON i.oid=x.indexrelid WHERE n.nspname='public' AND t.relname=$1 ORDER BY i.relname`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Index{}
	for rows.Next() {
		var item Index
		var columns []sql.NullString
		if err = rows.Scan(&item.Name, &item.Unique, &item.Primary, &item.Constraint, &item.Definition, pq.Array(&columns)); err != nil {
			return nil, err
		}
		item.Columns = []string{}
		for _, column := range columns {
			if column.Valid {
				item.Columns = append(item.Columns, column.String)
			}
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func CreateIndex(table string, index Index) error {
	if err := writableTable(table); err != nil {
		return err
	}
	if err := validateIdentifier(index.Name); err != nil {
		return err
	}
	if len(index.Columns) < 1 || len(index.Columns) > 16 {
		return ErrInvalid
	}
	seen := map[string]bool{}
	columns := []string{}
	for _, column := range index.Columns {
		if err := validateIdentifier(column); err != nil {
			return err
		}
		if seen[column] {
			return fmt.Errorf("%w: duplicate index column", ErrInvalid)
		}
		seen[column] = true
		columns = append(columns, quote(column))
	}
	tx, err := schemaTx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	unique := ""
	if index.Unique {
		unique = "UNIQUE "
	}
	_, err = tx.Exec("CREATE " + unique + "INDEX " + quote(index.Name) + " ON " + tableSQL(table) + " (" + strings.Join(columns, ",") + ")")
	if err != nil {
		return err
	}
	return tx.Commit()
}

func DeleteIndex(table, name string) error {
	if strings.HasPrefix(name, "cyan_locator_") {
		return fmt.Errorf("%w: stable record locator index is protected", ErrInvalid)
	}
	if err := writableTable(table); err != nil {
		return err
	}
	if err := validateIdentifier(name); err != nil {
		return err
	}
	tx, err := schemaTx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var protected bool
	err = tx.QueryRow(`SELECT x.indisprimary OR EXISTS(SELECT 1 FROM pg_constraint c WHERE c.conindid=x.indexrelid) FROM pg_index x JOIN pg_class t ON t.oid=x.indrelid JOIN pg_namespace n ON n.oid=t.relnamespace JOIN pg_class i ON i.oid=x.indexrelid WHERE n.nspname='public' AND t.relname=$1 AND i.relname=$2`, table, name).Scan(&protected)
	if err == sql.ErrNoRows {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if protected {
		return fmt.Errorf("%w: constraint-backed indexes must be changed through their constraint", ErrInvalid)
	}
	if _, err = tx.Exec("DROP INDEX " + tableSQL(name)); err != nil {
		return err
	}
	return tx.Commit()
}
