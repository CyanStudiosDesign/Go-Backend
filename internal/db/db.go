package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/lib/pq"
)

var db *sql.DB
var connectionDSN string
var mutationPool *sql.DB

var (
	ErrForbidden = errors.New("access denied")
	ErrInvalid   = errors.New("invalid input")
	ErrNotFound  = errors.New("not found")
)

type Reference struct {
	Table    string `json:"table"`
	Column   string `json:"column"`
	OnDelete string `json:"on_delete,omitempty"`
}

type Column struct {
	Reference *Reference `json:"reference,omitempty"`
	Name      string     `json:"name"`
	Type      string     `json:"type"`
	Generated string     `json:"generated,omitempty"`
	Required  bool       `json:"required,omitempty"`
	Unique    bool       `json:"unique,omitempty"`
	Default   *string    `json:"default,omitempty"`
	File      *FileField `json:"file,omitempty"`
}

var identifierPattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
var sizedTypePattern = regexp.MustCompile(`^(VARCHAR|CHAR)\([1-9][0-9]{0,4}\)$`)
var numericTypePattern = regexp.MustCompile(`^NUMERIC\([1-9][0-9]?(,[0-9]{1,2})?\)$`)

var allowedTypes = map[string]bool{
	"VARCHAR": true, "CHAR": true, "NUMERIC": true, "SMALLINT": true,
	"TEXT": true, "INTEGER": true, "BIGINT": true, "BOOLEAN": true,
	"DATE": true, "TIME": true, "TIMESTAMP": true, "TIMESTAMPTZ": true,
	"REAL": true, "DOUBLE PRECISION": true, "JSON": true, "JSONB": true, "UUID": true,
	"BYTEA": true, "INET": true, "CIDR": true, "MACADDR": true, "MONEY": true,
}

// internalTables are used by the tool itself (see db/migrations/0001_init.sql)
// and are hidden from the schema-management and generic CRUD APIs so, e.g.,
// password hashes and session tokens can never be read through /api/*.
var internalTables = map[string]bool{
	"auth_identities": true, "auth_oauth_states": true, "auth_handoffs": true, "storage_buckets": true, "storage_objects": true, "storage_retired_keys": true,
	"cyan_file_gc": true, "cyan_roles": true, "cyan_memberships": true, "cyan_policies": true, "cyan_validations": true, "cyan_audit": true, "cyan_integrations": true, "cyan_jobs": true,
	"auth_refresh_tokens": true, "signing_key_state": true, "project_settings": true,
	"schema_migrations":   true,
	"admin_users":         true,
	"sessions":            true,
	"auth_collections":    true,
	"collection_sessions": true,
	"collection_rules":    true,
	"auth_settings":       true,
	"auth_users":          true,
	"auth_sessions":       true,
	"auth_action_tokens":  true,
	"auth_magic_pending":  true,
	"file_fields":         true,
	"file_objects":        true,
	"field_permissions":   true, "managed_constraints": true,
}

func isInternalTable(name string) bool {
	return internalTables[strings.ToLower(name)]
}

// ConnectDB opens the connection pool used by every function in this
// package, retrying with backoff since a just-started Postgres (embedded or
// external) may not accept connections immediately.
func ConnectDB(dsn string) error {
	connectionDSN = dsn
	var err error

	db, err = sql.Open("postgres", dsn)
	if err != nil {
		return err
	}

	const maxAttempts = 10

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err = db.PingContext(ctx)
		cancel()
		if err == nil {
			mutationPool, err = sql.Open("postgres", dsn)
			if err != nil {
				return err
			}
			ConfigurePools(20, 5, 30*time.Minute, 5*time.Minute)
			return nil
		}

		if attempt == maxAttempts {
			break
		}

		time.Sleep(time.Duration(attempt) * 300 * time.Millisecond)
	}

	return fmt.Errorf("connecting to postgres after %d attempts: %w", maxAttempts, err)
}

// DB exposes the underlying pool so other internal packages (migrate, auth,
// bootstrap) can share the same connection rather than opening their own.
func DB() *sql.DB {
	return db
}

func Ping() error {
	return db.Ping()
}

func Close() error {
	if mutationPool != nil {
		_ = mutationPool.Close()
	}
	return db.Close()
}

func CreateTable(tableName string, columns []Column) error {
	if err := writableTable(tableName); err != nil {
		return err
	}

	parts := []string{"id SERIAL PRIMARY KEY"}
	seen := map[string]bool{"id": true}

	for _, column := range columns {
		definition, err := columnDefinition(column, seen)
		if err != nil {
			return err
		}

		parts = append(parts, definition)
	}

	query := fmt.Sprintf(
		"CREATE TABLE %s (%s)",
		tableSQL(tableName),
		strings.Join(parts, ", "),
	)

	tx, err := schemaTx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(query); err != nil {
		return err
	}
	if err = AttachAudit(tx, tableName); err != nil {
		return err
	}
	for _, column := range columns {
		if strings.EqualFold(column.Type, "FILE") {
			if _, err = tx.Exec("INSERT INTO file_fields(table_name,column_name) VALUES($1,$2)", tableName, column.Name); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func GetTables() ([]string, error) {
	rows, err := db.Query(`
		SELECT table_name
		FROM information_schema.tables
		WHERE table_schema = 'public'
		AND table_type = 'BASE TABLE'
		ORDER BY table_name
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tables := make([]string, 0)

	for rows.Next() {
		var table string

		if err := rows.Scan(&table); err != nil {
			return nil, err
		}

		if isInternalTable(table) {
			continue
		}

		tables = append(tables, table)
	}

	return tables, rows.Err()
}

func DropTable(tableName string) ([]string, error) {
	if err := validateIdentifier(tableName); err != nil {
		return nil, err
	}
	if isInternalTable(tableName) {
		return nil, ErrNotFound
	}

	tx, err := schemaTx()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("LOCK TABLE " + tableSQL(tableName) + " IN ACCESS EXCLUSIVE MODE"); err != nil {
		return nil, err
	}
	rows, err := tx.Query("SELECT storage_key FROM file_objects WHERE table_name=$1", tableName)
	if err != nil {
		return nil, err
	}
	keys := []string{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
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

	if _, err := tx.Exec("DELETE FROM file_fields WHERE table_name=$1", tableName); err != nil {
		return nil, err
	}
	if _, err := tx.Exec("DELETE FROM collection_sessions WHERE table_name = $1", tableName); err != nil {
		return nil, err
	}
	if _, err := tx.Exec("DELETE FROM collection_rules WHERE table_name = $1", tableName); err != nil {
		return nil, err
	}
	if _, err := tx.Exec("DELETE FROM auth_collections WHERE table_name = $1", tableName); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(
		"DROP TABLE " + tableSQL(tableName) + " CASCADE",
	); err != nil {
		return nil, err
	}
	for _, metadata := range []string{"field_permissions", "managed_constraints", "cyan_policies", "cyan_validations"} {
		if _, err = tx.Exec("DELETE FROM "+quote(metadata)+" WHERE table_name=$1", tableName); err != nil {
			return nil, err
		}
	}
	return keys, tx.Commit()
}

func GetColumns(tableName string) ([]Column, error) {
	if err := writableTable(tableName); err != nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT a.attname,format_type(a.atttypid,a.atttypmod),a.attnotnull,pg_get_expr(d.adbin,d.adrelid),EXISTS(SELECT 1 FROM pg_constraint c WHERE c.conrelid=t.oid AND c.contype='u' AND c.conkey=ARRAY[a.attnum]) FROM pg_attribute a JOIN pg_class t ON t.oid=a.attrelid JOIN pg_namespace n ON n.oid=t.relnamespace LEFT JOIN pg_attrdef d ON d.adrelid=t.oid AND d.adnum=a.attnum WHERE n.nspname='public' AND t.relname=$1 AND a.attnum>0 AND NOT a.attisdropped ORDER BY a.attnum`, tableName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := []Column{}
	for rows.Next() {
		var column Column
		var def sql.NullString
		if err = rows.Scan(&column.Name, &column.Type, &column.Required, &def, &column.Unique); err != nil {
			return nil, err
		}
		if def.Valid {
			value := def.String
			if column.Name == "id" && strings.Contains(strings.ToLower(value), "nextval(") && (column.Type == "integer" || column.Type == "bigint" || column.Type == "smallint") {
				column.Generated = "identity"
			} else {
				column.Default = &value
			}
		}
		columns = append(columns, column)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if len(columns) == 0 {
		return nil, ErrNotFound
	}
	fields, err := GetFileFields(tableName)
	if err != nil {
		return nil, err
	}
	for i := range columns {
		if field, ok := fields[columns[i].Name]; ok {
			columns[i].Type = "FILE"
			copy := field
			columns[i].File = &copy
		}
	}
	return columns, nil
}

func AddColumn(tableName string, column Column) error {
	return AddColumns(tableName, []Column{column})
}

func AddColumns(tableName string, columns []Column) error {
	if err := writableTable(tableName); err != nil {
		return err
	}

	if len(columns) == 0 {
		return fmt.Errorf(
			"%w: at least one column is required",
			ErrInvalid,
		)
	}

	seen := map[string]bool{"id": true}
	definitions := make([]string, 0, len(columns))

	for _, column := range columns {
		definition, err := columnDefinition(column, seen)
		if err != nil {
			return err
		}

		definitions = append(definitions, definition)
	}

	tx, err := schemaTx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, definition := range definitions {
		query := "ALTER TABLE " +
			tableSQL(tableName) +
			" ADD COLUMN " +
			definition

		if _, err := tx.Exec(query); err != nil {
			return err
		}
	}

	for _, column := range columns {
		if strings.EqualFold(column.Type, "FILE") {
			if _, err := tx.Exec("INSERT INTO file_fields(table_name,column_name) VALUES($1,$2)", tableName, column.Name); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// UpdateColumn can rename a column, change its type, or do both.
func UpdateColumn(tableName, oldName string, updated Column) error {
	patch := ColumnPatch{Name: updated.Name, Type: updated.Type, Default: updated.Default}
	if updated.Required {
		patch.Required = &updated.Required
	}
	if updated.Unique {
		patch.Unique = &updated.Unique
	}
	return PatchColumn(tableName, oldName, patch)
}

func AddForeignKey(tableName, columnName, referenceTable, referenceColumn string) error {
	name := "fk_" + tableName + "_" + columnName
	if len(name) > 63 {
		name = name[:63]
	}
	return SetConstraint(tableName, "", Constraint{Name: name, Kind: "foreign_key", Columns: []string{columnName}, ReferenceTable: referenceTable, ReferenceColumns: []string{referenceColumn}, OnDelete: "CASCADE"})
}

func AddRow(
	tableName string,
	values map[string]any,
) (int, error) {
	if err := validateIdentifier(tableName); err != nil {
		return 0, err
	}

	if isInternalTable(tableName) {
		return 0, ErrNotFound
	}

	if len(values) == 0 {
		var id int
		err := db.QueryRow("INSERT INTO " + tableSQL(tableName) + " DEFAULT VALUES RETURNING id").Scan(&id)
		return id, err
	}
	keys, err := valueKeys(values)
	if err != nil {
		return 0, err
	}

	columns := make([]string, len(keys))
	placeholders := make([]string, len(keys))
	arguments := make([]any, len(keys))

	for i, key := range keys {
		columns[i] = quote(key)
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		arguments[i] = values[key]
	}

	query := fmt.Sprintf(
		"INSERT INTO %s (%s) VALUES (%s) RETURNING id",
		tableSQL(tableName),
		strings.Join(columns, ", "),
		strings.Join(placeholders, ", "),
	)

	var id int

	err = db.QueryRow(query, arguments...).Scan(&id)

	return id, err
}

func GetRows(
	tableName string,
) ([]map[string]any, error) {
	if err := validateIdentifier(tableName); err != nil {
		return nil, err
	}

	if isInternalTable(tableName) {
		return nil, ErrNotFound
	}

	query := "SELECT * FROM " +
		tableSQL(tableName) +
		" ORDER BY id"

	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanRows(rows)
}

func GetRowByID(
	tableName string,
	id int,
) (map[string]any, error) {
	if err := validateIdentifier(tableName); err != nil {
		return nil, err
	}

	if isInternalTable(tableName) {
		return nil, ErrNotFound
	}

	query := "SELECT * FROM " +
		tableSQL(tableName) +
		" WHERE id = $1"

	rows, err := db.Query(query, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result, err := scanRows(rows)
	if err != nil {
		return nil, err
	}

	if len(result) == 0 {
		return nil, ErrNotFound
	}

	return result[0], nil
}

// GetRowByColumn returns the single row whose column equals value.
func GetRowByColumn(
	tableName string,
	column string,
	value any,
) (map[string]any, error) {
	if err := validateIdentifier(tableName); err != nil {
		return nil, err
	}

	if err := validateIdentifier(column); err != nil {
		return nil, err
	}

	if isInternalTable(tableName) {
		return nil, ErrNotFound
	}

	query := "SELECT * FROM " +
		tableSQL(tableName) +
		" WHERE " + quote(column) + " = $1"

	rows, err := db.Query(query, value)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result, err := scanRows(rows)
	if err != nil {
		return nil, err
	}

	if len(result) == 0 {
		return nil, ErrNotFound
	}

	return result[0], nil
}

// GetRowsWhere returns rows whose column equals value, ordered by id.
func GetRowsWhere(
	tableName string,
	column string,
	value any,
) ([]map[string]any, error) {
	if err := validateIdentifier(tableName); err != nil {
		return nil, err
	}

	if err := validateIdentifier(column); err != nil {
		return nil, err
	}

	if isInternalTable(tableName) {
		return nil, ErrNotFound
	}

	query := "SELECT * FROM " +
		tableSQL(tableName) +
		" WHERE " + quote(column) + " = $1 ORDER BY id"

	rows, err := db.Query(query, value)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanRows(rows)
}

func UpdateRow(
	tableName string,
	id int,
	values map[string]any,
) error {
	if err := validateIdentifier(tableName); err != nil {
		return err
	}

	if isInternalTable(tableName) {
		return ErrNotFound
	}

	keys, err := valueKeys(values)
	if err != nil {
		return err
	}

	updates := make([]string, len(keys))
	arguments := make([]any, 0, len(keys)+1)

	for i, key := range keys {
		updates[i] = fmt.Sprintf(
			"%s = $%d",
			quote(key),
			i+1,
		)

		arguments = append(arguments, values[key])
	}

	arguments = append(arguments, id)

	query := fmt.Sprintf(
		"UPDATE %s SET %s WHERE id = $%d",
		tableSQL(tableName),
		strings.Join(updates, ", "),
		len(arguments),
	)

	result, err := db.Exec(query, arguments...)

	return affectedRowError(result, err)
}

func DeleteRow(
	tableName string,
	id int,
) error {
	if err := validateIdentifier(tableName); err != nil {
		return err
	}

	if isInternalTable(tableName) {
		return ErrNotFound
	}

	result, err := db.Exec(
		"DELETE FROM "+tableSQL(tableName)+" WHERE id = $1",
		id,
	)

	return affectedRowError(result, err)
}

func validateIdentifier(value string) error {
	if len(value) > 63 || !identifierPattern.MatchString(value) {
		return fmt.Errorf(
			"%w: %q is not a valid name",
			ErrInvalid,
			value,
		)
	}

	return nil
}

func safeColumnType(value string) (string, error) {
	normalized := strings.ToUpper(
		strings.Join(strings.Fields(value), " "),
	)
	if strings.HasSuffix(normalized, "[]") {
		base := strings.TrimSuffix(normalized, "[]")
		if _, err := safeColumnType(base); err != nil {
			return "", err
		}
		return normalized, nil
	}

	if normalized == "FILE" {
		return "TEXT", nil
	}
	if allowedTypes[normalized] ||
		sizedTypePattern.MatchString(normalized) ||
		numericTypePattern.MatchString(normalized) {
		return normalized, nil
	}

	return "", fmt.Errorf(
		"%w: unsupported column type %q",
		ErrInvalid,
		value,
	)
}

func columnDefinition(
	column Column,
	seen map[string]bool,
) (string, error) {
	if strings.EqualFold(column.Type, "FILE") && column.Required {
		return "", fmt.Errorf("%w: file fields must be optional; upload after creating the record", ErrInvalid)
	}
	if err := validateIdentifier(column.Name); err != nil {
		return "", err
	}

	nameKey := strings.ToLower(column.Name)

	if seen[nameKey] {
		return "", fmt.Errorf(
			"%w: duplicate or reserved column %q",
			ErrInvalid,
			column.Name,
		)
	}

	seen[nameKey] = true

	columnType, err := safeColumnType(column.Type)
	if err != nil {
		return "", err
	}

	definition := quote(column.Name) + " " + columnType
	if strings.EqualFold(column.Generated, "identity") {
		if column.Type != "SMALLINT" && column.Type != "INTEGER" && column.Type != "BIGINT" { return "", fmt.Errorf("%w: identity columns must be integer types", ErrInvalid) }
		definition += " GENERATED BY DEFAULT AS IDENTITY"
	}
	if column.Default != nil {
		expression, err := safeDefault(*column.Default)
		if err != nil {
			return "", err
		}
		if strings.EqualFold(column.Type, "FILE") {
			return "", fmt.Errorf("%w: FILE columns cannot have defaults", ErrInvalid)
		}
		definition += " DEFAULT " + expression
	}
	if column.Required {
		definition += " NOT NULL"
	}
	if column.Unique {
		definition += " UNIQUE"
	}
	if column.Reference != nil {
		if strings.EqualFold(column.Type, "FILE") {
			return "", ErrInvalid
		}
		ref := column.Reference
		constraint, err := constraintSQL(Constraint{Name: column.Name + "_ref", Kind: "foreign_key", Columns: []string{column.Name}, ReferenceTable: ref.Table, ReferenceColumns: []string{ref.Column}, OnDelete: ref.OnDelete})
		if err != nil {
			return "", err
		}
		at := strings.Index(constraint, " REFERENCES ")
		if at < 0 {
			return "", ErrInvalid
		}
		definition += constraint[at:]
	}
	return definition, nil
}

func valueKeys(
	values map[string]any,
) ([]string, error) {
	if len(values) == 0 {
		return nil, fmt.Errorf(
			"%w: at least one value is required",
			ErrInvalid,
		)
	}

	keys := make([]string, 0, len(values))

	for key := range values {
		if err := validateIdentifier(key); err != nil {
			return nil, err
		}

		if strings.EqualFold(key, "id") {
			return nil, fmt.Errorf(
				"%w: id is generated automatically",
				ErrInvalid,
			)
		}

		keys = append(keys, key)
	}

	sort.Strings(keys)

	return keys, nil
}

func scanRows(
	rows *sql.Rows,
) ([]map[string]any, error) {
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	columnTypes, _ := rows.ColumnTypes()
	result := make([]map[string]any, 0)

	for rows.Next() {
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))

		for i := range values {
			pointers[i] = &values[i]
		}

		if err := rows.Scan(pointers...); err != nil {
			return nil, err
		}

		row := make(map[string]any, len(columns))

		for i, column := range columns {
			if bytes, ok := values[i].([]byte); ok {
				if i < len(columnTypes) && (columnTypes[i].DatabaseTypeName() == "JSON" || columnTypes[i].DatabaseTypeName() == "JSONB") {
					var decoded any
					if err := json.Unmarshal(bytes, &decoded); err != nil {
						return nil, err
					}
					row[column] = decoded
				} else {
					row[column] = string(bytes)
				}
			} else {
				row[column] = values[i]
			}
		}

		result = append(result, row)
	}

	return result, rows.Err()
}

func affectedRowError(
	result sql.Result,
	err error,
) error {
	if err != nil {
		return err
	}

	count, err := result.RowsAffected()
	if err != nil {
		return err
	}

	if count == 0 {
		return ErrNotFound
	}

	return nil
}

func quote(value string) string {
	return pq.QuoteIdentifier(value)
}

func tableSQL(tableName string) string {
	return quote("public") + "." + quote(tableName)
}

// ConfigurePools reserves connections for metadata/auth reads while mutations hold
// transactions. The combined maximum remains the configured connection budget.
func ConfigurePools(maxOpen, maxIdle int, lifetime, idle time.Duration) {
	if maxOpen < 2 {
		maxOpen = 2
	}
	writes := maxOpen / 2
	for pool, limit := range map[*sql.DB]int{db: maxOpen - writes, mutationPool: writes} {
		if pool == nil {
			continue
		}
		pool.SetMaxOpenConns(limit)
		idleLimit := max(0, maxIdle) - max(0, maxIdle)/2
		if pool == mutationPool {
			idleLimit = max(0, maxIdle) / 2
		}
		pool.SetMaxIdleConns(min(idleLimit, limit))
		pool.SetConnMaxLifetime(lifetime)
		pool.SetConnMaxIdleTime(idle)
	}
}
func TransactionPool() *sql.DB {
	if mutationPool != nil {
		return mutationPool
	}
	return db
}

// ConnectionDSN is used only for the dedicated PostgreSQL notification connection.
func ConnectionDSN() string { return connectionDSN }
