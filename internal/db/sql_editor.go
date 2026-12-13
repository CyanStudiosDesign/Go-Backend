package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
	"unicode"
)

// SingleSQL separates statements without mistaking quoted strings, dollar bodies
// or comments for delimiters. Transaction-control statements are never accepted.
func SingleSQL(text string) error {
	if len(text) == 0 || len(text) > 65536 {
		return ErrInvalid
	}
	clean := ""
	ended := false
	for i := 0; i < len(text); {
		c := text[i]
		if unicode.IsSpace(rune(c)) {
			if len(clean) < 100 {
				clean += " "
			}
			i++
			continue
		}
		if strings.HasPrefix(text[i:], "--") {
			j := strings.IndexByte(text[i:], '\n')
			if j < 0 {
				break
			}
			i += j + 1
			continue
		}
		if strings.HasPrefix(text[i:], "/*") {
			level := 1
			i += 2
			for i < len(text) && level > 0 {
				if strings.HasPrefix(text[i:], "/*") {
					level++
					i += 2
				} else if strings.HasPrefix(text[i:], "*/") {
					level--
					i += 2
				} else {
					i++
				}
			}
			if level != 0 {
				return ErrInvalid
			}
			continue
		}
		if ended {
			return fmt.Errorf("%w: run one SQL statement at a time", ErrInvalid)
		}
		if c == ';' {
			ended = true
			i++
			continue
		}
		if c == '\'' || c == '"' {
			quote := c
			i++
			closed := false
			for i < len(text) {
				if text[i] == 92 {
					return ErrInvalid
				}
				if text[i] == quote {
					if i+1 < len(text) && text[i+1] == quote {
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return ErrInvalid
			}
			clean += " "
			continue
		}
		if c == '$' {
			end := i + 1
			for end < len(text) && ((text[end] >= 'a' && text[end] <= 'z') || (text[end] >= 'A' && text[end] <= 'Z') || (text[end] >= '0' && text[end] <= '9') || text[end] == '_') {
				end++
			}
			if end < len(text) && text[end] == '$' {
				tag := text[i : end+1]
				closing := strings.Index(text[end+1:], tag)
				if closing < 0 {
					return ErrInvalid
				}
				i = end + 1 + closing + len(tag)
				clean += " "
				continue
			}
		}
		if len(clean) < 100 {
			clean += string(c)
		}
		i++
	}
	words := strings.Fields(clean)
	if len(words) == 0 {
		return ErrInvalid
	}
	keyword := strings.ToUpper(words[0])
	for _, allowed := range []string{"SELECT", "WITH", "EXPLAIN", "SHOW", "VALUES", "TABLE", "INSERT", "UPDATE", "DELETE", "CREATE", "ALTER", "DROP", "TRUNCATE", "COMMENT", "GRANT", "REVOKE"} {
		if strings.HasPrefix(keyword, allowed) && (len(keyword) == len(allowed) || !unicode.IsLetter(rune(keyword[len(allowed)]))) {
			return nil
		}
	}
	return fmt.Errorf("%w: unsupported SQL statement or transaction control", ErrInvalid)
}

type SQLResult struct {
	Columns   []string         `json:"columns"`
	Rows      []map[string]any `json:"rows"`
	Truncated bool             `json:"truncated"`
	Duration  int64            `json:"duration_ms"`
}

func ExecuteSQL(ctx context.Context, statement string, write bool) (SQLResult, error) {
	result := SQLResult{}
	if err := SingleSQL(statement); err != nil {
		return result, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	started := time.Now()
	tx, err := TransactionPool().BeginTx(ctx, &sql.TxOptions{ReadOnly: !write})
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SET LOCAL statement_timeout='5s'; SET LOCAL lock_timeout='2s'; SET LOCAL standard_conforming_strings=on"); err != nil {
		return result, err
	}
	lock := "pg_advisory_xact_lock_shared"
	if write {
		lock = "pg_advisory_xact_lock"
	}
	if _, err = tx.ExecContext(ctx, "SELECT "+lock+"(851972026)"); err != nil {
		return result, err
	}
	rows, err := tx.QueryContext(ctx, statement)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	result.Columns, err = rows.Columns()
	if result.Columns == nil {
		result.Columns = []string{}
	}
	if err != nil {
		return result, err
	}
	result.Rows = []map[string]any{}
	totalBytes := 0
	for rows.Next() {
		if len(result.Rows) >= 1000 {
			result.Truncated = true
			break
		}
		values := make([]any, len(result.Columns))
		ptr := make([]any, len(values))
		for i := range values {
			ptr[i] = &values[i]
		}
		if err = rows.Scan(ptr...); err != nil {
			return result, err
		}
		record := map[string]any{}
		for i, key := range result.Columns {
			value := values[i]
			if b, ok := value.([]byte); ok {
				value = string(b)
			}
			totalBytes += len(fmt.Sprint(value))
			record[key] = value
		}
		if totalBytes > 5<<20 {
			return result, fmt.Errorf("%w: SQL result exceeds 5 MiB", ErrInvalid)
		}
		result.Rows = append(result.Rows, record)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	if write {
		pending, err := tx.QueryContext(ctx, `SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace JOIN pg_attribute a ON a.attrelid=c.oid AND a.attname='id' AND NOT a.attisdropped JOIN pg_type t ON t.oid=a.atttypid WHERE n.nspname='public' AND c.relkind='r' AND t.typname IN ('int2','int4','int8') AND (NOT EXISTS(SELECT 1 FROM pg_trigger g WHERE g.tgrelid=c.oid AND g.tgname='cyan_record_audit') OR NOT EXISTS(SELECT 1 FROM pg_trigger g WHERE g.tgrelid=c.oid AND g.tgname='cyan_record_files_cleanup'))`)
		if err != nil {
			return result, err
		}
		tables := []string{}
		for pending.Next() {
			var name string
			if err = pending.Scan(&name); err != nil {
				pending.Close()
				return result, err
			}
			tables = append(tables, name)
		}
		err = pending.Err()
		pending.Close()
		if err != nil {
			return result, err
		}
		for _, table := range tables {
			if err = AttachAudit(tx, table); err != nil {
				return result, err
			}
		}
	}
	if err = tx.Commit(); err != nil {
		return result, err
	}
	result.Duration = time.Since(started).Milliseconds()
	return result, nil
}
