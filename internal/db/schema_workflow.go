package db

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/lib/pq"

	"sort"
	"strings"
)

type CollectionSchema struct {
	PrimaryKey   []string              `json:"primary_key,omitempty"`
	Policies     []Policy              `json:"policies"`
	Validations  map[string]Validation `json:"validations"`
	Name         string                `json:"name"`
	Columns      []Column              `json:"columns"`
	Constraints  []Constraint          `json:"constraints"`
	Indexes      []Index               `json:"indexes"`
	Rules        []CollectionRule      `json:"rules"`
	Fields       []FieldPermission     `json:"fields"`
	AuthIdentity string                `json:"auth_identity,omitempty"`
}
type Schema struct {
	Roles       []RoleDefinition   `json:"roles,omitempty"`
	Version     int                `json:"version"`
	Collections []CollectionSchema `json:"collections"`
	Hash        string             `json:"hash,omitempty"`
	Warnings    []string           `json:"warnings,omitempty"`
}
type SchemaPlan struct {
	CurrentHash string   `json:"current_hash"`
	Changes     []string `json:"changes"`
	Destructive bool     `json:"destructive"`
	Warnings    []string `json:"warnings"`
}

func canonicalType(kind string) string {
	kind = strings.ToUpper(kind)
	kind = strings.ReplaceAll(kind, "CHARACTER VARYING", "VARCHAR")
	kind = strings.ReplaceAll(kind, "CHARACTER(", "CHAR(")
	kind = strings.ReplaceAll(kind, "TIMESTAMP WITHOUT TIME ZONE", "TIMESTAMP")
	kind = strings.ReplaceAll(kind, "TIMESTAMP WITH TIME ZONE", "TIMESTAMPTZ")
	return kind
}
func schemaHash(s Schema) string {
	s.Hash = ""
	s.Warnings = nil
	encoded, _ := json.Marshal(s)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}
func exportSchema() (Schema, error) {
	s := Schema{Version: 1, Collections: []CollectionSchema{}}
	var err error
	s.Roles, err = RoleDefinitions()
	if err != nil {
		return s, err
	}
	tables, err := GetTables()
	if err != nil {
		return s, err
	}
	sort.Strings(tables)
	for _, table := range tables {
		c := CollectionSchema{Name: table}
		c.PrimaryKey, err = PrimaryKey(table)
		if err != nil {
			return s, err
		}
		c.Columns, err = GetColumns(table)
		if err != nil {
			return s, err
		}
		filtered := []Column{}
		for _, column := range c.Columns {
			if column.Name == "id" && canonicalType(column.Type) == "INTEGER" && len(c.PrimaryKey) == 1 && c.PrimaryKey[0] == "id" {
				continue
			}
			column.Type = canonicalType(column.Type)
			column.Unique = false
			filtered = append(filtered, column)
		}
		c.Columns = filtered
		c.Constraints, err = GetConstraints(table)
		if err != nil {
			return s, err
		}
		constraints := []Constraint{}
		for _, constraint := range c.Constraints {
			if constraint.Kind == "primary_key" {
				continue
			}
			if constraint.Kind == "check" && constraint.Check == nil {
				s.Warnings = append(s.Warnings, table+"."+constraint.Name+": unmanaged CHECK cannot be applied")
			}
			if constraint.Kind == "exclusion" {
				s.Warnings = append(s.Warnings, table+": exclusion constraint unsupported")
			}
			constraint.Definition = ""
			constraints = append(constraints, constraint)
		}
		c.Constraints = constraints
		indexes, err := GetIndexes(table)
		if err != nil {
			return s, err
		}
		c.Indexes = []Index{}
		for _, index := range indexes {
			if index.Primary || index.Constraint {
				continue
			}
			expected := " USING btree ("
			if !strings.Contains(index.Definition, expected) || strings.Contains(index.Definition, " WHERE ") || strings.Contains(index.Definition, " INCLUDE ") || len(index.Columns) == 0 {
				s.Warnings = append(s.Warnings, table+"."+index.Name+": advanced index unsupported")
			}
			parts := []string{}
			for _, col := range index.Columns {
				parts = append(parts, pq.QuoteIdentifier(col))
			}
			expectedParts := strings.Join(parts, ", ")
			actual := index.Definition
			unquoted := strings.Join(index.Columns, ", ")
			if !strings.HasSuffix(actual, "("+expectedParts+")") && !strings.HasSuffix(actual, "("+unquoted+")") {
				s.Warnings = append(s.Warnings, table+"."+index.Name+": advanced index definition unsupported")
			}
			index.Definition = ""
			c.Indexes = append(c.Indexes, index)
		}
		c.Rules, err = GetCollectionRules(table)
		if err != nil {
			return s, err
		}
		c.Fields, err = GetFieldPermissions(table)
		if err != nil {
			return s, err
		}
		c.Policies, err = Policies(table)
		if err != nil {
			return s, err
		}
		c.Validations, err = Validations(table)
		if err != nil {
			return s, err
		}
		c.AuthIdentity, _ = GetAuthCollection(table)
		s.Collections = append(s.Collections, c)
	}
	s.Hash = schemaHash(s)
	return s, nil
}
func ExportSchema() (Schema, error) {
	tx, err := schemaTx()
	if err != nil {
		return Schema{}, err
	}
	defer tx.Rollback()
	return exportSchema()
}
func validateSchema(s Schema) error {
	if s.Version != 1 || len(s.Collections) > 200 {
		return fmt.Errorf("%w: schema version must be 1, maximum 200 collections", ErrInvalid)
	}
	tables := map[string]map[string]bool{}
	for _, c := range s.Collections {
		if err := writableTable(c.Name); err != nil {
			return err
		}
		if _, ok := tables[c.Name]; ok {
			return ErrInvalid
		}
		seen := map[string]bool{}
		if len(c.Columns) > 200 {
			return ErrInvalid
		}
		for _, column := range c.Columns {
			if _, err := columnDefinition(column, seen); err != nil {
				return err
			}
			if column.Unique {
				return fmt.Errorf("%w: schema unique rules belong in constraints", ErrInvalid)
			}
			if column.File != nil {
				if column.Type != "FILE" || column.File.MaxBytes < 1 || column.File.MaxBytes > 50<<20 || len(column.File.MIMETypes) == 0 || len(column.File.MIMETypes) > 20 {
					return ErrInvalid
				}
			}
		}
		if len(c.PrimaryKey) > 0 {
			if _, err := identifiers(c.PrimaryKey); err != nil {
				return err
			}
			for _, name := range c.PrimaryKey {
				if !seen[name] {
					return ErrInvalid
				}
			}
		}
		tables[c.Name] = seen
	}
	for _, c := range s.Collections {
		columns := tables[c.Name]
		names := map[string]bool{}
		for _, constraint := range c.Constraints {
			if names[constraint.Name] {
				return ErrInvalid
			}
			names[constraint.Name] = true
			if _, err := constraintSQL(constraint); err != nil {
				return err
			}
			for _, column := range constraint.Columns {
				if !columns[column] {
					return ErrInvalid
				}
			}
			if constraint.Kind == "foreign_key" {
				for _, column := range constraint.ReferenceColumns {
					if !tables[constraint.ReferenceTable][column] {
						return ErrInvalid
					}
				}
			}
			if constraint.Check != nil && !columns[constraint.Check.Column] {
				return ErrInvalid
			}
		}
		for _, index := range c.Indexes {
			if index.Primary || index.Constraint || index.Definition != "" {
				return ErrInvalid
			}
			if err := validateIdentifier(index.Name); err != nil {
				return err
			}
			if _, err := identifiers(index.Columns); err != nil {
				return err
			}
			for _, column := range index.Columns {
				if !columns[column] {
					return ErrInvalid
				}
			}
		}
		rules := map[string]bool{}
		for _, rule := range c.Rules {
			if rules[rule.Operation] {
				return ErrInvalid
			}
			rules[rule.Operation] = true
			switch rule.Operation {
			case "create", "read", "update", "delete":
			default:
				return ErrInvalid
			}
			switch rule.Rule {
			case "public", "authenticated", "admin":
			case "owner":
				if !columns[rule.OwnerColumn] {
					return ErrInvalid
				}
			default:
				return ErrInvalid
			}
		}
		fields := map[string]bool{}
		for _, p := range c.Fields {
			if fields[p.Column] || !columns[p.Column] || p.Column == "id" || p.Column == "password_hash" {
				return ErrInvalid
			}
			fields[p.Column] = true
			for _, rule := range []string{p.Read, p.Write} {
				switch rule {
				case "inherit", "public", "authenticated", "admin":
				case "owner":
					if !columns[p.OwnerColumn] {
						return ErrInvalid
					}
				default:
					return ErrInvalid
				}
			}
		}
		if c.AuthIdentity != "" && !columns[c.AuthIdentity] {
			return ErrInvalid
		}
	}
	return validateApplicationSchema(s)
}
func planSchema(current, target Schema) (SchemaPlan, error) {
	p := SchemaPlan{CurrentHash: current.Hash, Changes: []string{}, Warnings: append([]string{}, current.Warnings...)}
	if err := validateSchema(target); err != nil {
		return p, err
	}
	if !sameSchemaValue(current.Roles, target.Roles) && target.Roles != nil {
		p.Changes = append(p.Changes, "update role definitions")
	}
	old := map[string]CollectionSchema{}
	next := map[string]CollectionSchema{}
	for _, c := range current.Collections {
		old[c.Name] = c
	}
	for _, c := range target.Collections {
		next[c.Name] = c
		if previous, ok := old[c.Name]; !ok {
			p.Changes = append(p.Changes, "create collection "+c.Name)
		} else if !sameSchemaValue(previous, c) {
			p.Changes = append(p.Changes, "alter collection "+c.Name)
			if len(c.PrimaryKey) > 0 && !sameSchemaValue(previous.PrimaryKey, c.PrimaryKey) {
				p.Destructive = true
			}
			cols := map[string]Column{}
			for _, column := range c.Columns {
				cols[column.Name] = column
			}
			for _, column := range previous.Columns {
				n, ok := cols[column.Name]
				if !ok || n.Type != column.Type {
					p.Destructive = true
				}
			}
			for _, constraint := range previous.Constraints {
				found := false
				for _, n := range c.Constraints {
					if sameSchemaValue(n, constraint) {
						found = true
					}
				}
				if !found {
					p.Destructive = true
				}
			}
		}
	}
	for _, c := range current.Collections {
		if _, ok := next[c.Name]; !ok {
			p.Changes = append(p.Changes, "drop collection "+c.Name)
			p.Destructive = true
		}
	}
	for _, c := range target.Collections {
		previous, ok := old[c.Name]
		if !ok {
			continue
		}
		before := map[string]Column{}
		after := map[string]Column{}
		for _, col := range previous.Columns {
			before[col.Name] = col
		}
		for _, col := range c.Columns {
			after[col.Name] = col
			if oldCol, exists := before[col.Name]; !exists {
				p.Changes = append(p.Changes, "add column "+c.Name+"."+col.Name)
			} else if !sameSchemaValue(oldCol, col) {
				p.Changes = append(p.Changes, "alter column "+c.Name+"."+col.Name)
			}
		}
		for _, col := range previous.Columns {
			if _, exists := after[col.Name]; !exists {
				p.Changes = append(p.Changes, "drop column "+c.Name+"."+col.Name)
			}
		}
		if !sameSchemaValue(previous.Constraints, c.Constraints) {
			p.Changes = append(p.Changes, "update constraints "+c.Name)
		}
		if !sameSchemaValue(previous.Indexes, c.Indexes) {
			p.Changes = append(p.Changes, "update indexes "+c.Name)
		}
		if !sameSchemaValue(previous.Rules, c.Rules) || !sameSchemaValue(previous.Fields, c.Fields) {
			p.Changes = append(p.Changes, "update access rules "+c.Name)
		}
	}
	sort.Strings(p.Changes)
	return p, nil
}
func DiffSchema(target Schema) (SchemaPlan, error) {
	current, err := ExportSchema()
	if err != nil {
		return SchemaPlan{}, err
	}
	return planSchema(current, target)
}
func ApplySchema(target Schema, expectedHash string, allowDestructive bool) (SchemaPlan, []string, error) {
	tx, err := schemaTx()
	if err != nil {
		return SchemaPlan{}, nil, err
	}
	defer tx.Rollback()
	current, err := exportSchema()
	if err != nil {
		return SchemaPlan{}, nil, err
	}
	plan, err := planSchema(current, target)
	if err != nil {
		return plan, nil, err
	}
	if expectedHash == "" || expectedHash != current.Hash {
		return plan, nil, fmt.Errorf("%w: schema changed; run diff again", ErrInvalid)
	}
	if len(plan.Changes) == 0 {
		return plan, []string{}, nil
	}
	if len(plan.Warnings) > 0 {
		return plan, nil, fmt.Errorf("%w: unsupported existing schema; resolve export warnings first", ErrInvalid)
	}
	if plan.Destructive && !allowDestructive {
		return plan, nil, fmt.Errorf("%w: destructive changes require allow_destructive", ErrInvalid)
	}
	// All changes, constraints, and access metadata commit together.
	exec := func(query string, args ...any) error { _, e := tx.Exec(query, args...); return e }
	old := map[string]CollectionSchema{}
	next := map[string]CollectionSchema{}
	for _, c := range current.Collections {
		old[c.Name] = c
	}
	for _, c := range target.Collections {
		next[c.Name] = c
	}
	// Drop foreign keys first, then other managed constraints and simple indexes.
	for _, kind := range []string{"foreign_key", "other"} {
		for _, c := range current.Collections {
			for _, constraint := range c.Constraints {
				if (constraint.Kind == "foreign_key") != (kind == "foreign_key") {
					continue
				}
				if err = exec("ALTER TABLE " + tableSQL(c.Name) + " DROP CONSTRAINT " + quote(constraint.Name)); err != nil {
					return plan, nil, err
				}
			}
		}
	}
	for _, c := range current.Collections {
		for _, index := range c.Indexes {
			if err = exec("DROP INDEX " + tableSQL(index.Name)); err != nil {
				return plan, nil, err
			}
		}
	}
	keys := []string{}
	cleanupFiles := func(table, column string) error {
		q := "SELECT storage_key FROM file_objects WHERE table_name=$1"
		args := []any{table}
		if column != "" {
			q += " AND column_name=$2"
			args = append(args, column)
		}
		rows, e := tx.Query(q, args...)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var key string
			if e = rows.Scan(&key); e != nil {
				return e
			}
			keys = append(keys, key)
		}
		return rows.Err()
	}
	for _, c := range current.Collections {
		if _, ok := next[c.Name]; !ok {
			if err = cleanupFiles(c.Name, ""); err != nil {
				return plan, nil, err
			}
			if err = exec("DROP TABLE " + tableSQL(c.Name) + " RESTRICT"); err != nil {
				return plan, nil, err
			}
			for _, meta := range []string{"file_fields", "collection_rules", "collection_sessions", "auth_collections", "field_permissions", "managed_constraints", "cyan_policies", "cyan_validations"} {
				if err = exec("DELETE FROM "+quote(meta)+" WHERE table_name=$1", c.Name); err != nil {
					return plan, nil, err
				}
			}
		}
	}
	for _, c := range target.Collections {
		previous, exists := old[c.Name]
		if !exists {
			parts := []string{}
			seen := map[string]bool{}
			hasID := false
			for _, column := range c.Columns {
				if column.Name == "id" { hasID = true }
				definition, e := columnDefinition(column, seen)
				if e != nil {
					return plan, nil, e
				}
				parts = append(parts, definition)
			}
			if !hasID { parts = append([]string{"id SERIAL UNIQUE"}, parts...) }
			if len(c.PrimaryKey) > 0 { parts = append(parts, "PRIMARY KEY ("+mustIdentifiers(c.PrimaryKey)+")") } else { parts = append(parts, "PRIMARY KEY (id)") }
			if err = exec("CREATE TABLE " + tableSQL(c.Name) + " (" + strings.Join(parts, ",") + ")"); err != nil {
				return plan, nil, err
			}
		} else {
			existing := map[string]Column{}
			wanted := map[string]Column{}
			for _, column := range previous.Columns {
				existing[column.Name] = column
			}
			for _, column := range c.Columns {
				wanted[column.Name] = column
			}
			for _, column := range previous.Columns {
				n, ok := wanted[column.Name]
				if !ok {
					if err = cleanupFiles(c.Name, column.Name); err != nil {
						return plan, nil, err
					}
					if err = exec("ALTER TABLE " + tableSQL(c.Name) + " DROP COLUMN " + quote(column.Name) + " RESTRICT"); err != nil {
						return plan, nil, err
					}
					if err = exec("DELETE FROM file_fields WHERE table_name=$1 AND column_name=$2", c.Name, column.Name); err != nil {
						return plan, nil, err
					}
				} else if (column.Type == "FILE") != (n.Type == "FILE") {
					return plan, nil, fmt.Errorf("%w: FILE type conversions require the column endpoint", ErrInvalid)
				}
			}
			for _, column := range c.Columns {
				previous, ok := existing[column.Name]
				if !ok {
					definition, e := columnDefinition(column, map[string]bool{"id": true})
					if e != nil {
						return plan, nil, e
					}
					if err = exec("ALTER TABLE " + tableSQL(c.Name) + " ADD COLUMN " + definition); err != nil {
						return plan, nil, err
					}
					continue
				}
				if sameSchemaValue(previous, column) {
					continue
				}
				base := "ALTER TABLE " + tableSQL(c.Name) + " ALTER COLUMN " + quote(column.Name)
				if err = exec(base + " DROP DEFAULT"); err != nil {
					return plan, nil, err
				}
				if column.Type != previous.Type {
					kind, _ := safeColumnType(column.Type)
					if err = exec(base + " TYPE " + kind + " USING " + quote(column.Name) + "::" + kind); err != nil {
						return plan, nil, err
					}
				}
				if column.Default != nil {
					definition, _ := safeDefault(*column.Default)
					if err = exec(base + " SET DEFAULT " + definition); err != nil {
						return plan, nil, err
					}
				}
				nullable := " DROP NOT NULL"
				if column.Required {
					nullable = " SET NOT NULL"
				}
				if err = exec(base + nullable); err != nil {
					return plan, nil, err
				}
			}
		}
		for _, column := range c.Columns {
			if column.Type == "FILE" {
				field := column.File
				if field == nil {
					field = &FileField{Protected: true, MaxBytes: 5 << 20, MIMETypes: []string{"image/png", "image/jpeg", "application/pdf", "text/plain"}}
				}
				if err = exec(`INSERT INTO file_fields(table_name,column_name,protected,max_bytes,mime_types) VALUES($1,$2,$3,$4,$5) ON CONFLICT(table_name,column_name) DO UPDATE SET protected=excluded.protected,max_bytes=excluded.max_bytes,mime_types=excluded.mime_types`, c.Name, column.Name, field.Protected, field.MaxBytes, pq.Array(field.MIMETypes)); err != nil {
					return plan, nil, err
				}
			}
		}
		for _, meta := range []string{"collection_rules", "field_permissions", "managed_constraints"} {
			if err = exec("DELETE FROM "+quote(meta)+" WHERE table_name=$1", c.Name); err != nil {
				return plan, nil, err
			}
		}
		for _, rule := range c.Rules {
			if err = exec("INSERT INTO collection_rules(table_name,operation,rule,owner_column) VALUES($1,$2,$3,$4)", c.Name, rule.Operation, rule.Rule, rule.OwnerColumn); err != nil {
				return plan, nil, err
			}
		}
		for _, p := range c.Fields {
			if err = exec("INSERT INTO field_permissions(table_name,column_name,read_rule,write_rule,owner_column) VALUES($1,$2,$3,$4,$5)", c.Name, p.Column, p.Read, p.Write, p.OwnerColumn); err != nil {
				return plan, nil, err
			}
		}
		if c.AuthIdentity != previous.AuthIdentity {
			return plan, nil, fmt.Errorf("%w: change authentication through auth endpoints before exporting", ErrInvalid)
		}
	}
	for _, c := range target.Collections {
		for _, constraint := range c.Constraints {
			definition, _ := constraintSQL(constraint)
			if err = exec("ALTER TABLE " + tableSQL(c.Name) + " ADD CONSTRAINT " + quote(constraint.Name) + " " + definition); err != nil {
				return plan, nil, err
			}
			spec, _ := json.Marshal(constraint)
			if err = exec("INSERT INTO managed_constraints(table_name,constraint_name,spec) VALUES($1,$2,$3)", c.Name, constraint.Name, string(spec)); err != nil {
				return plan, nil, err
			}
		}
		for _, index := range c.Indexes {
			cols, _ := identifiers(index.Columns)
			unique := ""
			if index.Unique {
				unique = "UNIQUE "
			}
			if err = exec("CREATE " + unique + "INDEX " + quote(index.Name) + " ON " + tableSQL(c.Name) + " (" + cols + ")"); err != nil {
				return plan, nil, err
			}
		}
	}
	if err = applyApplicationSchema(tx, target); err != nil {
		return plan, nil, err
	}
	for _, collection := range target.Collections {
		if err = AttachAudit(tx, collection.Name); err != nil {
			return plan, nil, err
		}
	}
	return plan, keys, tx.Commit()
}

func sameSchemaValue(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
