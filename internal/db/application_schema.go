package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

type RoleDefinition struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var rolePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)

func RoleDefinitions() ([]RoleDefinition, error) {
	rows, err := db.Query("SELECT id,name FROM cyan_roles ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	roles := []RoleDefinition{}
	for rows.Next() {
		var role RoleDefinition
		if err = rows.Scan(&role.ID, &role.Name); err != nil {
			return nil, err
		}
		roles = append(roles, role)
	}
	return roles, rows.Err()
}
func schemaSpec(c Column) fieldSpec {
	kind := canonicalType(c.Type)
	switch {
	case strings.HasPrefix(kind, "VARCHAR"), strings.HasPrefix(kind, "CHAR"):
		kind = "character varying"
	case strings.HasPrefix(kind, "NUMERIC"):
		kind = "numeric"
	case kind == "FILE":
		kind = "text"
	default:
		kind = strings.ToLower(kind)
	}
	if kind == "timestamptz" {
		kind = "timestamp with time zone"
	}
	if kind == "timestamp" {
		kind = "timestamp without time zone"
	}
	return fieldSpec{name: c.Name, kind: kind, nullable: !c.Required}
}
func validateApplicationSchema(s Schema) error {
	if len(s.Roles) > 1000 {
		return ErrInvalid
	}
	roles := map[string]bool{"public": true, "authenticated": true}
	for _, role := range s.Roles {
		if !rolePattern.MatchString(role.ID) || roles[role.ID] || role.ID == "admin" || len(role.Name) < 1 || len(role.Name) > 100 {
			return ErrInvalid
		}
		roles[role.ID] = true
	}
	for _, c := range s.Collections {
		columns := map[string]Column{}
		for _, column := range c.Columns {
			columns[column.Name] = column
		}
		seen := map[string]bool{}
		if len(c.Policies) > 400 {
			return ErrInvalid
		}
		for _, p := range c.Policies {
			if !roles[p.Role] || seen[p.Role+":"+p.Operation] {
				return ErrInvalid
			}
			specs := map[string]fieldSpec{"id": {name: "id", kind: "integer"}}
			for name, col := range columns {
				specs[name] = schemaSpec(col)
			}
			if err := validateCondition(specs, p.Condition); err != nil {
				return err
			}
			seen[p.Role+":"+p.Operation] = true
			if p.Operation != "create" && p.Operation != "read" && p.Operation != "update" && p.Operation != "delete" {
				return ErrInvalid
			}
			switch p.Mode {
			case "all", "none":
				if p.Column != "" {
					return ErrInvalid
				}
			case "owner", "member":
				if _, ok := columns[p.Column]; !ok || p.Column == "id" || p.Role == "public" {
					return ErrInvalid
				}
			default:
				return ErrInvalid
			}
			if p.Mode == "owner" {
				kind := schemaSpec(columns[p.Column]).kind
				if kind != "uuid" && kind != "text" && kind != "character varying" {
					return fmt.Errorf("%w: owner requires a UUID or text column", ErrInvalid)
				}
			}
		}
		for column, rule := range c.Validations {
			spec, ok := columns[column]
			if !ok || spec.Type == "FILE" || column == "password_hash" {
				return ErrInvalid
			}
			if err := validateRuleSpec(schemaSpec(spec), rule); err != nil {
				return err
			}
		}
	}
	return nil
}
func applyApplicationSchema(tx *sql.Tx, s Schema) error {
	for _, role := range s.Roles {
		if _, err := tx.Exec("INSERT INTO cyan_roles(id,name) VALUES($1,$2) ON CONFLICT(id) DO UPDATE SET name=excluded.name", role.ID, role.Name); err != nil {
			return err
		}
	}
	for _, c := range s.Collections {
		if len(c.PrimaryKey) > 0 {
			if err := setPrimaryKeyTx(tx, c.Name, c.PrimaryKey); err != nil {
				return err
			}
		}
		if c.Policies != nil {
			var previouslyConfigured bool
			if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM cyan_policies WHERE table_name=$1)", c.Name).Scan(&previouslyConfigured); err != nil {
				return err
			}
			if _, err := tx.Exec("DELETE FROM cyan_policies WHERE table_name=$1", c.Name); err != nil {
				return err
			}
			policies := c.Policies
			// An explicit empty matrix denies access, rather than reviving legacy rules.
			if len(policies) == 0 && previouslyConfigured {
				policies = []Policy{{Role: "public", Operation: "read", Mode: "none"}}
			}
			for _, p := range policies {
				raw, _ := json.Marshal(p.Condition)
				if p.Condition == nil {
					raw = []byte("{}")
				}
				if _, err := tx.Exec("INSERT INTO cyan_policies(table_name,role_id,operation,mode,column_name,condition) VALUES($1,$2,$3,$4,$5,$6)", c.Name, p.Role, p.Operation, p.Mode, p.Column, string(raw)); err != nil {
					return err
				}
			}
		}
		var orphaned bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM cyan_policies p WHERE p.table_name=$1 AND p.column_name<>'' AND NOT EXISTS(SELECT 1 FROM pg_attribute a WHERE a.attrelid=to_regclass('public.'||quote_ident(p.table_name)) AND a.attname=p.column_name AND NOT a.attisdropped))`, c.Name).Scan(&orphaned); err != nil {
			return err
		}
		if orphaned {
			return fmt.Errorf("%w: remove role grants that reference dropped columns", ErrInvalid)
		}
		if c.Validations != nil {
			if _, err := tx.Exec("DELETE FROM cyan_validations WHERE table_name=$1", c.Name); err != nil {
				return err
			}
			for column, rule := range c.Validations {
				rows, err := tx.Query("SELECT " + quote(column) + " FROM " + tableSQL(c.Name))
				if err != nil {
					return err
				}
				for rows.Next() {
					var value any
					if err = rows.Scan(&value); err != nil {
						rows.Close()
						return err
					}
					if err = checkRule(column, value, rule); err != nil {
						rows.Close()
						return fmt.Errorf("%w: existing records violate target validation", ErrInvalid)
					}
				}
				err = rows.Err()
				rows.Close()
				if err != nil {
					return err
				}
				raw, _ := json.Marshal(rule)
				if _, err = tx.Exec("INSERT INTO cyan_validations(table_name,column_name,rules) VALUES($1,$2,$3)", c.Name, column, string(raw)); err != nil {
					return err
				}
			}
		}
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM cyan_validations v WHERE v.table_name=$1 AND NOT EXISTS(SELECT 1 FROM pg_attribute a WHERE a.attrelid=to_regclass('public.'||quote_ident(v.table_name)) AND a.attname=v.column_name AND NOT a.attisdropped))`, c.Name).Scan(&orphaned); err != nil {
			return err
		}
		if orphaned {
			return fmt.Errorf("%w: remove validation rules that reference dropped columns", ErrInvalid)
		}
	}
	return nil
}
