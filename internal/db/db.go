package db

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/lib/pq"
)

var db *sql.DB

var (
	ErrInvalid  = errors.New("invalid input")
	ErrNotFound = errors.New("not found")
)

type Column struct {
	Name     string     `json:"name"`
	Type     string     `json:"type"`
	Required bool       `json:"required,omitempty"`
	File     *FileField `json:"file,omitempty"`
}

var identifierPattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
var sizedTypePattern = regexp.MustCompile(`^(VARCHAR|CHAR)\([1-9][0-9]{0,4}\)$`)
var numericTypePattern = regexp.MustCompile(`^NUMERIC\([1-9][0-9]?(,[0-9]{1,2})?\)$`)

var allowedTypes = map[string]bool{
	"TEXT": true, "INTEGER": true, "BIGINT": true, "BOOLEAN": true,
	"DATE": true, "TIMESTAMP": true, "TIMESTAMPTZ": true,
	"REAL": true, "DOUBLE PRECISION": true, "JSONB": true, "UUID": true,
}

// internalTables are used by the tool itself (see db/migrations/0001_init.sql)
// and are hidden from the schema-management and generic CRUD APIs so, e.g.,
// password hashes and session tokens can never be read through /api/*.
var internalTables = map[string]bool{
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
	"file_fields":         true,
	"file_objects":        true,
}

func isInternalTable(name string) bool {
	return internalTables[strings.ToLower(name)]
}

// ConnectDB opens the connection pool used by every function in this
// package, retrying with backoff since a just-started Postgres (embedded or
// external) may not accept connections immediately.
func ConnectDB(dsn string) error {
	var err error

	db, err = sql.Open("postgres", dsn)
	if err != nil {
		return err
	}

	const maxAttempts = 10

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err = db.Ping(); err == nil {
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
	return db.Close()
}

func CreateTable(tableName string, columns []Column) error {
	if err := validateIdentifier(tableName); err != nil {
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

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(query); err != nil {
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

	tx, err := db.Begin()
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
	return keys, tx.Commit()
}

func GetColumns(tableName string) ([]Column, error) {
	if err := validateIdentifier(tableName); err != nil {
		return nil, err
	}

	rows, err := db.Query(`
		SELECT column_name, data_type, is_nullable
		FROM information_schema.columns
		WHERE table_schema = 'public'
		AND table_name = $1
		ORDER BY ordinal_position
	`, tableName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	columns := make([]Column, 0)

	for rows.Next() {
		var column Column

		var nullable string
		if err := rows.Scan(&column.Name, &column.Type, &nullable); err != nil {
			return nil, err
		}

		column.Required = nullable == "NO"
		columns = append(columns, column)
	}

	if len(columns) == 0 {
		return nil, ErrNotFound
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	fileFields, err := GetFileFields(tableName)
	if err != nil {
		return nil, err
	}
	for i := range columns {
		if field, ok := fileFields[columns[i].Name]; ok {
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
	if err := validateIdentifier(tableName); err != nil {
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

	tx, err := db.Begin()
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
func UpdateColumn(
	tableName string,
	oldName string,
	updated Column,
) error {
	if err := validateIdentifier(tableName); err != nil {
		return err
	}

	if err := validateIdentifier(oldName); err != nil {
		return err
	}

	if updated.Name == "" {
		updated.Name = oldName
	}

	if err := validateIdentifier(updated.Name); err != nil {
		return err
	}

	if strings.EqualFold(oldName, "id") ||
		strings.EqualFold(updated.Name, "id") {
		return fmt.Errorf(
			"%w: the generated id column cannot be changed",
			ErrInvalid,
		)
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var fileField bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM file_fields WHERE table_name=$1 AND column_name=$2)", tableName, oldName).Scan(&fileField); err != nil {
		return err
	}
	if fileField && updated.Type != "" && !strings.EqualFold(updated.Type, "FILE") {
		return fmt.Errorf("%w: file fields cannot be converted to another type", ErrInvalid)
	}
	currentName := oldName

	if updated.Name != oldName {
		query := fmt.Sprintf(
			"ALTER TABLE %s RENAME COLUMN %s TO %s",
			tableSQL(tableName),
			quote(oldName),
			quote(updated.Name),
		)

		if _, err := tx.Exec(query); err != nil {
			return err
		}

		if _, err := tx.Exec("UPDATE file_fields SET column_name=$1 WHERE table_name=$2 AND column_name=$3", updated.Name, tableName, oldName); err != nil {
			return err
		}
		currentName = updated.Name
	}

	if updated.Type != "" {
		columnType, err := safeColumnType(updated.Type)
		if err != nil {
			return err
		}

		query := fmt.Sprintf(
			"ALTER TABLE %s ALTER COLUMN %s TYPE %s USING %s::%s",
			tableSQL(tableName),
			quote(currentName),
			columnType,
			quote(currentName),
			columnType,
		)

		if _, err := tx.Exec(query); err != nil {
			return err
		}
	}

	if strings.EqualFold(updated.Type, "FILE") && !fileField {
		if _, err := tx.Exec("INSERT INTO file_fields(table_name,column_name) VALUES($1,$2)", tableName, currentName); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func AddForeignKey(
	tableName string,
	columnName string,
	referenceTable string,
	referenceColumn string,
) error {
	identifiers := []string{
		tableName,
		columnName,
		referenceTable,
		referenceColumn,
	}

	for _, value := range identifiers {
		if err := validateIdentifier(value); err != nil {
			return err
		}
	}

	constraint := "fk_" + tableName + "_" + columnName

	if len(constraint) > 63 {
		constraint = constraint[:63]
	}

	query := fmt.Sprintf(
		`ALTER TABLE %s
		ADD CONSTRAINT %s
		FOREIGN KEY (%s)
		REFERENCES %s (%s)
		ON DELETE CASCADE`,
		tableSQL(tableName),
		quote(constraint),
		quote(columnName),
		tableSQL(referenceTable),
		quote(referenceColumn),
	)

	_, err := db.Exec(query)
	return err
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
	if !identifierPattern.MatchString(value) {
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
	if column.Required {
		definition += " NOT NULL"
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
				row[column] = string(bytes)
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
