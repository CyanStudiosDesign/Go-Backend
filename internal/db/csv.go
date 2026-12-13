package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

func ParseCSV(table string, header []string, records [][]string) ([]map[string]any, error) {
	specs, err := fields(table)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, name := range header {
		if _, ok := specs[name]; !ok || name == "id" || name == "password_hash" || seen[name] {
			return nil, ErrInvalid
		}
		seen[name] = true
	}
	result := []map[string]any{}
	for index, record := range records {
		if len(record) != len(header) {
			return nil, ErrInvalid
		}
		values := map[string]any{}
		for i, text := range record {
			key := header[i]
			spec := specs[key]
			if text == `\D` {
				continue
			}
			if text == `\N` {
				values[key] = nil
				continue
			}
			if strings.HasPrefix(text, `\\`) {
				text = text[1:]
			}
			var value any = text
			switch spec.kind {
			case "smallint", "integer", "bigint", "numeric", "real", "double precision":
				if text == "" {
					continue
				}
				value = json.Number(text)
			case "boolean":
				if text == "" {
					continue
				}
				value, err = strconv.ParseBool(text)
			case "json", "jsonb":
				if text == "" {
					continue
				}
				decoder := json.Unmarshal([]byte(text), &value)
				if decoder != nil {
					err = decoder
				}
			case "date", "timestamp with time zone", "timestamp without time zone", "uuid":
				if text == "" {
					continue
				}
			}
			if err != nil {
				return nil, fmt.Errorf("%w: CSV row %d column %s", ErrInvalid, index+2, key)
			}
			values[key] = value
		}
		candidate := map[string]any{}
		for k, v := range values {
			candidate[k] = v
		}
		if err = ValidateValues(table, candidate, true); err != nil {
			return nil, fmt.Errorf("CSV row %d: %w", index+2, err)
		}
		result = append(result, values)
	}
	return result, nil
}
func ExportRows(ctx context.Context, table string) ([]string, []map[string]any, error) {
	if err := writableTable(table); err != nil {
		return nil, nil, err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SET LOCAL statement_timeout='5s'"); err != nil {
		return nil, nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT * FROM "+tableSQL(table)+" ORDER BY id LIMIT 10001")
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, nil, err
	}
	items, err := scanRows(rows)
	if len(items) > 10000 {
		return nil, nil, fmt.Errorf("%w: CSV export is limited to 10000 records", ErrInvalid)
	}
	return columns, items, err
}
