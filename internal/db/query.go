package db

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/hooks"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Page struct {
	NextCursor string           `json:"nextCursor,omitempty"`
	Items      []map[string]any `json:"items"`
	Page       int              `json:"page"`
	PerPage    int              `json:"perPage"`
	TotalItems int              `json:"totalItems"`
	TotalPages int              `json:"totalPages"`
}

type fieldSpec struct {
	name, kind string
	nullable   bool
	maximum    sql.NullInt64
	hasDefault bool
}

func fields(table string) (map[string]fieldSpec, error) {
	if err := validateIdentifier(table); err != nil {
		return nil, err
	}
	if isInternalTable(table) {
		return nil, ErrNotFound
	}
	rows, err := db.Query(`SELECT column_name,data_type,is_nullable,character_maximum_length,column_default IS NOT NULL FROM information_schema.columns WHERE table_schema='public' AND table_name=$1`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]fieldSpec{}
	for rows.Next() {
		var f fieldSpec
		var nullable string
		if err := rows.Scan(&f.name, &f.kind, &nullable, &f.maximum, &f.hasDefault); err != nil {
			return nil, err
		}
		f.nullable = nullable == "YES"
		result[f.name] = f
	}
	if len(result) == 0 {
		return nil, ErrNotFound
	}
	return result, rows.Err()
}

var uuidValue = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func checkedValue(f fieldSpec, value any) (any, error) {
	bad := func() (any, error) {
		return nil, fmt.Errorf("%w: invalid value for %s (%s)", ErrInvalid, f.name, f.kind)
	}
	if value == nil {
		if !f.nullable {
			return bad()
		}
		return nil, nil
	}
	switch f.kind {
	case "text", "character varying", "character":
		s, ok := value.(string)
		if !ok || (f.maximum.Valid && int64(len([]rune(s))) > f.maximum.Int64) {
			return bad()
		}
		return s, nil
	case "uuid":
		s, ok := value.(string)
		if !ok || !uuidValue.MatchString(s) {
			return bad()
		}
		return s, nil
	case "boolean":
		if _, ok := value.(bool); !ok {
			return bad()
		}
		return value, nil
	case "smallint", "integer", "bigint":
		s := fmt.Sprint(value)
		switch value.(type) {
		case json.Number, int, int64, float64:
		default:
			return bad()
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || (f.kind == "integer" && (n < math.MinInt32 || n > math.MaxInt32)) || (f.kind == "smallint" && (n < math.MinInt16 || n > math.MaxInt16)) {
			return bad()
		}
		return n, nil
	case "real", "double precision", "numeric":
		switch value.(type) {
		case json.Number, float64, int, int64:
		default:
			return bad()
		}
		s := fmt.Sprint(value)
		n, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
			return bad()
		}
		return s, nil
	case "date", "timestamp without time zone", "timestamp with time zone":
		s, ok := value.(string)
		if !ok {
			return bad()
		}
		layouts := []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02T15:04"}
		if f.kind == "date" {
			layouts = []string{"2006-01-02"}
		}
		for _, layout := range layouts {
			if _, err := time.Parse(layout, s); err == nil {
				return s, nil
			}
		}
		return bad()
	case "json", "jsonb":
		encoded, err := json.Marshal(value)
		if err != nil {
			return bad()
		}
		return string(encoded), nil
	}
	return bad()
}

// ValidateValues rejects unknown fields and type mismatches before executing writes.
func ValidateValues(table string, values map[string]any, creating bool) error {
	specs, err := fields(table)
	if err != nil {
		return err
	}
	if _, err := valueKeys(values); err != nil && !(creating && len(values) == 0) {
		return err
	}
	fileFields, err := GetFileFields(table)
	if err != nil {
		return err
	}
	for key, value := range values {
		f, ok := specs[key]
		if !ok || key == "password_hash" {
			return fmt.Errorf("%w: unknown or protected field %s", ErrInvalid, key)
		}
		if _, ok := fileFields[key]; ok {
			return fmt.Errorf("%w: use the file upload endpoint for %s", ErrInvalid, key)
		}
		if _, useDefault := value.(DefaultValue); useDefault {
			if !f.hasDefault && !f.nullable {
				return fmt.Errorf("%w: %s has no default", ErrInvalid, key)
			}
			continue
		}
		checked, err := checkedValue(f, value)
		if err != nil {
			return err
		}
		values[key] = checked
	}
	if creating {
		for name, f := range specs {
			if name != "id" && !f.nullable && !f.hasDefault {
				if _, ok := values[name]; !ok {
					return fmt.Errorf("%w: %s is required", ErrInvalid, name)
				}
			}
		}
	}
	if len(values) == 0 && !creating {
		return fmt.Errorf("%w: at least one writable field is required", ErrInvalid)
	}
	return nil
}

func positiveOption(q url.Values, name string, fallback, max int) (int, error) {
	if q.Get(name) == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(q.Get(name))
	if err != nil || n < 1 || n > max {
		return 0, fmt.Errorf("%w: %s must be between 1 and %d", ErrInvalid, name, max)
	}
	return n, nil
}

func ListRows(ctx context.Context, table string, q url.Values, ownerColumn string, owner any, hidden ...map[string]bool) (*Page, error) {
	specs, err := fields(table)
	if err != nil {
		return nil, err
	}
	blocked := map[string]bool{}
	if len(hidden) > 0 {
		blocked = hidden[0]
	}
	for key, values := range q {
		if len(values) != 1 {
			return nil, fmt.Errorf("%w: duplicate query parameter", ErrInvalid)
		}
		switch key {
		case "page", "perPage", "sort", "filter", "q", "envelope", "expand", "select", "cursor":
		default:
			return nil, fmt.Errorf("%w: unknown query parameter %s", ErrInvalid, key)
		}
	}
	page, err := positiveOption(q, "page", 1, 1000000)
	if err != nil {
		return nil, err
	}
	perPage, err := positiveOption(q, "perPage", 50, 200)
	if err != nil {
		return nil, err
	}
	if q.Get("envelope") != "" && q.Get("envelope") != "true" && q.Get("envelope") != "false" {
		return nil, fmt.Errorf("%w: invalid envelope", ErrInvalid)
	}
	conditions := []string{}
	cursorMode := q.Get("cursor") != ""
	if cursorMode && (q.Get("page") != "" || q.Get("sort") != "" && q.Get("sort") != "id") {
		return nil, fmt.Errorf("%w: cursor pagination uses ascending id order without page", ErrInvalid)
	}

	args := []any{}
	bind := func(value any) string { args = append(args, value); return fmt.Sprintf("$%d", len(args)) }
	if ownerColumn != "" {
		if _, ok := specs[ownerColumn]; !ok {
			return nil, ErrInvalid
		}
		conditions = append(conditions, quote(ownerColumn)+" = "+bind(owner))
	}
	if text := q.Get("filter"); text != "" {
		if len(text) > 16384 {
			return nil, ErrInvalid
		}
		var node any
		decoder := json.NewDecoder(strings.NewReader(text))
		decoder.UseNumber()
		if err := decoder.Decode(&node); err != nil || !json.Valid([]byte(text)) {
			return nil, ErrInvalid
		}
		budget := 100
		predicate, err := filterSQL(node, specs, blocked, bind, 0, &budget)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, predicate)
	}
	if search := q.Get("q"); search != "" {
		if len(search) > 200 {
			return nil, ErrInvalid
		}
		alternatives := []string{}
		parameter := bind("%" + escapeLike(search) + "%")
		for name, f := range specs {
			if !blocked[name] && name != "password_hash" && (f.kind == "text" || f.kind == "character varying") {
				alternatives = append(alternatives, quote(name)+" ILIKE "+parameter)
			}
		}
		if len(alternatives) > 0 {
			conditions = append(conditions, "("+strings.Join(alternatives, " OR ")+")")
		}
	}
	order := []string{}
	seen := map[string]bool{}
	if text := q.Get("sort"); text != "" {
		parts := strings.Split(text, ",")
		if len(parts) > 3 {
			return nil, ErrInvalid
		}
		for _, part := range parts {
			direction := " ASC"
			if strings.HasPrefix(part, "-") {
				direction = " DESC"
				part = part[1:]
			}
			if _, ok := specs[part]; !ok || blocked[part] || part == "password_hash" || seen[part] {
				return nil, ErrInvalid
			}
			seen[part] = true
			order = append(order, quote(part)+direction)
		}
	}
	if !seen["id"] {
		order = append(order, `"id" ASC`)
	}
	if token := q.Get("cursor"); token != "" && token != "start" {
		raw, err := base64.RawURLEncoding.DecodeString(token)
		if err != nil || len(raw) > 20 {
			return nil, ErrInvalid
		}
		id, err := strconv.ParseInt(string(raw), 10, 64)
		if err != nil || id < 1 {
			return nil, ErrInvalid
		}
		conditions = append(conditions, "id>"+bind(id))
	}
	conditions = append(conditions, ScopePredicate(ctx, "read", &args))
	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	session := CurrentRecordSession(ctx)
	var tx *sql.Tx
	if session != nil {
		tx = session.Tx
	} else {
		tx, err = TransactionPool().BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
	}
	event := hooks.Event{ScriptDepth: hooks.Depth(ctx), Collection: table, Operation: "read", Actor: CurrentScope(ctx).Actor, Values: map[string]any{}}
	if err = hooks.RunBefore(ctx, tx, &event); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	result := &Page{Page: page, PerPage: perPage}
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+tableSQL(table)+" AS __cyan_row"+where, args...).Scan(&result.TotalItems); err != nil {
		return nil, err
	}
	fetchSize := perPage
	if cursorMode {
		fetchSize++
	}
	args = append(args, fetchSize, (page-1)*perPage)
	rows, err := tx.QueryContext(ctx, "SELECT * FROM "+tableSQL(table)+" AS __cyan_row"+where+" ORDER BY "+strings.Join(order, ",")+fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)-1, len(args)), args...)
	if err != nil {
		return nil, err
	}
	result.Items, err = scanRows(rows)
	rows.Close()
	if err != nil {
		return nil, err
	}
	if session == nil {
		if err := tx.Commit(); err != nil {
			return nil, err
		}
	}
	if cursorMode && len(result.Items) > perPage {
		result.Items = result.Items[:perPage]
		result.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprint(result.Items[perPage-1]["id"])))
	}
	event.After = map[string]any{"items": result.Items}
	if session != nil {
		*session.Events = append(*session.Events, event)
	} else {
		AfterCommit([]hooks.Event{event})
	}
	result.TotalPages = (result.TotalItems + perPage - 1) / perPage
	return result, nil
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// Owner conditions are part of the SQL mutation, avoiding a check/write race.
func UpdateRowScoped(table string, id int, values map[string]any, ownerColumn string, owner any) error {
	if err := validateIdentifier(table); err != nil {
		return err
	}
	if isInternalTable(table) {
		return ErrNotFound
	}
	keys, err := valueKeys(values)
	if err != nil {
		return err
	}
	args := []any{}
	updates := []string{}
	for _, key := range keys {
		args = append(args, values[key])
		updates = append(updates, fmt.Sprintf("%s=$%d", quote(key), len(args)))
	}
	args = append(args, id)
	where := fmt.Sprintf("id=$%d", len(args))
	if ownerColumn != "" {
		if err := validateIdentifier(ownerColumn); err != nil {
			return err
		}
		args = append(args, owner)
		where += fmt.Sprintf(" AND %s=$%d", quote(ownerColumn), len(args))
	}
	result, err := db.Exec("UPDATE "+tableSQL(table)+" SET "+strings.Join(updates, ",")+" WHERE "+where, args...)
	return affectedRowError(result, err)
}

func DeleteRowScoped(table string, id int, ownerColumn string, owner any) ([]string, error) {
	if err := validateIdentifier(table); err != nil {
		return nil, err
	}
	if isInternalTable(table) {
		return nil, ErrNotFound
	}
	args := []any{id}
	where := "id=$1"
	if ownerColumn != "" {
		if err := validateIdentifier(ownerColumn); err != nil {
			return nil, err
		}
		args = append(args, owner)
		where += " AND " + quote(ownerColumn) + "=$2"
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := tx.Exec("DELETE FROM "+tableSQL(table)+" WHERE "+where, args...)
	if err := affectedRowError(result, err); err != nil {
		return nil, err
	}
	rows, err := tx.Query("DELETE FROM file_objects WHERE table_name=$1 AND record_id=$2 RETURNING storage_key", table, id)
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
	return keys, tx.Commit()
}
