package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/lib/pq"
	"strings"
)

// Check is a structured comparison; raw SQL is never accepted from clients.
type Check struct {
	Column   string `json:"column"`
	Operator string `json:"operator"`
	Value    any    `json:"value,omitempty"`
}
type Constraint struct {
	Name             string   `json:"name"`
	Kind             string   `json:"kind"`
	Columns          []string `json:"columns,omitempty"`
	ReferenceTable   string   `json:"reference_table,omitempty"`
	ReferenceColumns []string `json:"reference_columns,omitempty"`
	OnDelete         string   `json:"on_delete,omitempty"`
	OnUpdate         string   `json:"on_update,omitempty"`
	Check            *Check   `json:"check,omitempty"`
	Definition       string   `json:"definition,omitempty"`
}

func identifiers(names []string) (string, error) {
	if len(names) < 1 || len(names) > 16 {
		return "", ErrInvalid
	}
	seen := map[string]bool{}
	parts := []string{}
	for _, name := range names {
		if err := validateIdentifier(name); err != nil {
			return "", err
		}
		if seen[name] {
			return "", ErrInvalid
		}
		seen[name] = true
		parts = append(parts, quote(name))
	}
	return strings.Join(parts, ","), nil
}
func constraintSQL(c Constraint) (string, error) {
	if err := validateIdentifier(c.Name); err != nil {
		return "", err
	}
	cols, err := identifiers(c.Columns)
	if err != nil && c.Kind != "check" {
		return "", err
	}
	switch c.Kind {
	case "unique":
		return "UNIQUE (" + cols + ")", nil
	case "foreign_key":
		if err := writableTable(c.ReferenceTable); err != nil {
			return "", err
		}
		refs, err := identifiers(c.ReferenceColumns)
		if err != nil || len(c.Columns) != len(c.ReferenceColumns) {
			return "", ErrInvalid
		}
		action := func(s string) (string, error) {
			s = strings.ToUpper(s)
			if s == "" {
				s = "NO ACTION"
			}
			switch s {
			case "NO ACTION", "RESTRICT", "CASCADE", "SET NULL", "SET DEFAULT":
				return s, nil
			}
			return "", ErrInvalid
		}
		del, err := action(c.OnDelete)
		if err != nil {
			return "", err
		}
		upd, err := action(c.OnUpdate)
		if err != nil {
			return "", err
		}
		return "FOREIGN KEY (" + cols + ") REFERENCES " + tableSQL(c.ReferenceTable) + " (" + refs + ") ON DELETE " + del + " ON UPDATE " + upd, nil
	case "check":
		if c.Check == nil {
			return "", ErrInvalid
		}
		if err := validateIdentifier(c.Check.Column); err != nil {
			return "", err
		}
		op := strings.ToUpper(c.Check.Operator)
		column := quote(c.Check.Column)
		if op == "IS NULL" || op == "IS NOT NULL" {
			return "CHECK (" + column + " " + op + ")", nil
		}
		switch op {
		case "=", "<>", ">", ">=", "<", "<=":
		default:
			return "", ErrInvalid
		}
		var literal string
		switch value := c.Check.Value.(type) {
		case string:
			literal = "'" + strings.ReplaceAll(value, "'", "''") + "'"
		case bool:
			literal = fmt.Sprint(value)
		case float64, json.Number, int, int64:
			literal = fmt.Sprint(value)
		default:
			return "", ErrInvalid
		}
		if _, err := safeDefault(literal); err != nil {
			return "", err
		}
		return "CHECK (" + column + " " + op + " " + literal + ")", nil
	}
	return "", ErrInvalid
}
func GetConstraints(table string) ([]Constraint, error) {
	if err := writableTable(table); err != nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT c.conname,c.contype::text,ARRAY(SELECT a.attname::text FROM unnest(c.conkey) WITH ORDINALITY k(num,pos) JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=k.num ORDER BY k.pos),COALESCE(rt.relname,''),ARRAY(SELECT a.attname::text FROM unnest(c.confkey) WITH ORDINALITY k(num,pos) JOIN pg_attribute a ON a.attrelid=c.confrelid AND a.attnum=k.num ORDER BY k.pos),c.confdeltype::text,c.confupdtype::text,pg_get_constraintdef(c.oid),m.spec FROM pg_constraint c JOIN pg_class t ON t.oid=c.conrelid JOIN pg_namespace n ON n.oid=t.relnamespace LEFT JOIN pg_class rt ON rt.oid=c.confrelid LEFT JOIN managed_constraints m ON m.table_name=t.relname AND m.constraint_name=c.conname WHERE n.nspname='public' AND t.relname=$1 AND c.contype<>'n' ORDER BY c.conname`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Constraint{}
	actions := map[string]string{"a": "NO ACTION", "r": "RESTRICT", "c": "CASCADE", "n": "SET NULL", "d": "SET DEFAULT"}
	for rows.Next() {
		var c Constraint
		var kind, del, upd string
		var spec []byte
		if err = rows.Scan(&c.Name, &kind, pq.Array(&c.Columns), &c.ReferenceTable, pq.Array(&c.ReferenceColumns), &del, &upd, &c.Definition, &spec); err != nil {
			return nil, err
		}
		c.Kind = map[string]string{"p": "primary_key", "u": "unique", "f": "foreign_key", "c": "check", "x": "exclusion"}[kind]
		if kind == "f" {
			c.OnDelete = actions[del]
			c.OnUpdate = actions[upd]
		}
		if len(spec) > 0 {
			var managed Constraint
			if json.Unmarshal(spec, &managed) == nil {
				c.Check = managed.Check
			}
		}
		result = append(result, c)
	}
	return result, rows.Err()
}
func SetConstraint(table, old string, c Constraint) error {
	if err := writableTable(table); err != nil {
		return err
	}
	definition, err := constraintSQL(c)
	if err != nil {
		return err
	}
	tx, err := schemaTx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if old != "" {
		if err = dropConstraint(tx, table, old); err != nil {
			return err
		}
	}
	if _, err = tx.Exec("ALTER TABLE " + tableSQL(table) + " ADD CONSTRAINT " + quote(c.Name) + " " + definition); err != nil {
		return err
	}
	encoded, _ := json.Marshal(c)
	if _, err = tx.Exec("INSERT INTO managed_constraints(table_name,constraint_name,spec) VALUES($1,$2,$3) ON CONFLICT(table_name,constraint_name) DO UPDATE SET spec=excluded.spec", table, c.Name, string(encoded)); err != nil {
		return err
	}
	return tx.Commit()
}
func dropConstraint(tx *sql.Tx, table, name string) error {
	if err := validateIdentifier(name); err != nil {
		return err
	}
	var kind string
	if err := tx.QueryRow(`SELECT c.contype::text FROM pg_constraint c JOIN pg_class t ON t.oid=c.conrelid JOIN pg_namespace n ON n.oid=t.relnamespace WHERE n.nspname='public' AND t.relname=$1 AND c.conname=$2`, table, name).Scan(&kind); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return err
	}
	if kind == "p" || kind == "n" {
		return fmt.Errorf("%w: primary keys are immutable; edit NOT NULL through the column required property", ErrInvalid)
	}
	if _, err := tx.Exec("ALTER TABLE " + tableSQL(table) + " DROP CONSTRAINT " + quote(name) + " RESTRICT"); err != nil {
		return err
	}
	_, err := tx.Exec("DELETE FROM managed_constraints WHERE table_name=$1 AND constraint_name=$2", table, name)
	return err
}
func DeleteConstraint(table, name string) error {
	if err := writableTable(table); err != nil {
		return err
	}
	tx, err := schemaTx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = dropConstraint(tx, table, name); err != nil {
		return err
	}
	return tx.Commit()
}

func pruneConstraints(tx *sql.Tx) error {
	_, err := tx.Exec(`DELETE FROM managed_constraints m WHERE NOT EXISTS(SELECT 1 FROM pg_constraint c JOIN pg_class t ON t.oid=c.conrelid JOIN pg_namespace n ON n.oid=t.relnamespace WHERE n.nspname='public' AND t.relname=m.table_name AND c.conname=m.constraint_name)`)
	return err
}
