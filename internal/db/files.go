package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/hooks"
	"github.com/lib/pq"
)

type FileField struct {
	Protected bool     `json:"protected"`
	MaxBytes  int64    `json:"max_bytes"`
	MIMETypes []string `json:"mime_types"`
}

type FileObject struct {
	ID         string `json:"id"`
	Filename   string `json:"filename"`
	MIMEType   string `json:"mime_type"`
	Size       int64  `json:"size"`
	StorageKey string `json:"-"`
}

func GetFileFields(table string) (map[string]FileField, error) {
	rows, err := db.Query("SELECT column_name,protected,max_bytes,mime_types FROM file_fields WHERE table_name=$1", table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]FileField{}
	for rows.Next() {
		var name string
		var field FileField
		if err := rows.Scan(&name, &field.Protected, &field.MaxBytes, pq.Array(&field.MIMETypes)); err != nil {
			return nil, err
		}
		result[name] = field
	}
	return result, rows.Err()
}

func GetFileField(table, column string) (FileField, error) {
	items, err := GetFileFields(table)
	if err != nil {
		return FileField{}, err
	}
	field, ok := items[column]
	if !ok {
		return FileField{}, ErrNotFound
	}
	return field, nil
}

func SetFileField(table, column string, field FileField) error {
	if err := validateIdentifier(table); err != nil {
		return err
	}
	if isInternalTable(table) {
		return ErrNotFound
	}
	if err := validateIdentifier(column); err != nil {
		return err
	}
	if field.MaxBytes < 1 || field.MaxBytes > 50<<20 || len(field.MIMETypes) == 0 || len(field.MIMETypes) > 20 {
		return ErrInvalid
	}
	for _, kind := range field.MIMETypes {
		if len(kind) > 120 {
			return ErrInvalid
		}
	}
	var kind string
	if err := db.QueryRow("SELECT data_type FROM information_schema.columns WHERE table_schema='public' AND table_name=$1 AND column_name=$2", table, column).Scan(&kind); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if kind != "text" {
		return fmt.Errorf("%w: file fields require a TEXT column", ErrInvalid)
	}
	tx, err := schemaTx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`INSERT INTO file_fields(table_name,column_name,protected,max_bytes,mime_types) VALUES($1,$2,$3,$4,$5) ON CONFLICT(table_name,column_name) DO UPDATE SET protected=EXCLUDED.protected,max_bytes=EXCLUDED.max_bytes,mime_types=EXCLUDED.mime_types`, table, column, field.Protected, field.MaxBytes, pq.Array(field.MIMETypes))
	if err != nil {
		return err
	}
	return tx.Commit()
}

func CurrentFile(table, column string, id int, ownerColumn string, owner any) (*FileObject, error) {
	if err := validateIdentifier(table); err != nil {
		return nil, err
	}
	if err := validateIdentifier(column); err != nil {
		return nil, err
	}
	if isInternalTable(table) {
		return nil, ErrNotFound
	}
	var file FileObject
	query := `SELECT f.id,f.filename,f.mime_type,f.size_bytes,f.storage_key FROM file_objects f JOIN ` + tableSQL(table) + ` r ON r.id=f.record_id AND r.` + quote(column) + `=f.id::text WHERE f.table_name=$1 AND f.column_name=$2 AND f.record_id=$3`
	args := []any{table, column, id}
	if ownerColumn != "" {
		if err := validateIdentifier(ownerColumn); err != nil {
			return nil, err
		}
		query += " AND r." + quote(ownerColumn) + "=$4"
		args = append(args, owner)
	}
	err := db.QueryRow(query, args...).Scan(&file.ID, &file.Filename, &file.MIMEType, &file.Size, &file.StorageKey)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &file, err
}

// ReplaceFile locks the record and rechecks ownership inside the transaction.
func ReplaceFile(ctx context.Context, table, column string, id int, file *FileObject, ownerColumn string, owner any, expected ...string) (string, error) {
	if err := validateIdentifier(table); err != nil {
		return "", err
	}
	if err := validateIdentifier(column); err != nil {
		return "", err
	}
	if isInternalTable(table) {
		return "", ErrNotFound
	}
	where := "id=$1"
	args := []any{id}
	if ownerColumn != "" {
		if err := validateIdentifier(ownerColumn); err != nil {
			return "", err
		}
		where += " AND " + quote(ownerColumn) + "=$2"
		args = append(args, owner)
	}
	where += " AND " + ScopePredicate(ctx, "update", &args)
	tx, err := BeginRecords(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var previous sql.NullString
	err = tx.QueryRowContext(ctx, "SELECT "+quote(column)+" FROM "+tableSQL(table)+" AS __cyan_row WHERE "+where+" FOR UPDATE", args...).Scan(&previous)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if len(expected) > 0 && expected[0] != "" && (!previous.Valid || previous.String != expected[0]) {
		return "", fmt.Errorf("%w: file changed; refresh the file list", ErrInvalid)
	}
	before, err := LockRecord(ctx, tx, table, "update", id, ownerColumn, owner)
	if err != nil {
		return "", err
	}
	var proposed any
	if file != nil {
		proposed = file.ID
	}
	event := hooks.Event{Collection: table, Operation: "update", ID: id, Actor: CurrentScope(ctx).Actor, Before: before, Values: map[string]any{column: proposed}}
	if err = hooks.RunBefore(ctx, tx, &event); err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if len(event.Values) != 1 || fmt.Sprint(event.Values[column]) != fmt.Sprint(proposed) {
		return "", fmt.Errorf("%w: file hooks cannot replace the uploaded file reference", ErrInvalid)
	}
	oldKey := ""
	if previous.Valid && uuidValue.MatchString(previous.String) {
		err = tx.QueryRowContext(ctx, `DELETE FROM file_objects WHERE id=$1 AND table_name=$2 AND column_name=$3 AND record_id=$4 RETURNING storage_key`, previous.String, table, column, id).Scan(&oldKey)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
	}
	var newID any
	if file != nil {
		newID = file.ID
		_, err = tx.ExecContext(ctx, `INSERT INTO file_objects(id,table_name,column_name,record_id,filename,mime_type,size_bytes,storage_key) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, file.ID, table, column, id, file.Filename, file.MIMEType, file.Size, file.StorageKey)
		if err != nil {
			return "", err
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE "+tableSQL(table)+" SET "+quote(column)+"=$1 WHERE id=$2", newID, id); err != nil {
		return "", err
	}
	after, err := LockRecord(ctx, tx, table, "update", id, ownerColumn, owner)
	if err != nil {
		return "", err
	}
	event.After = after
	if err = ValidateRules(table, after); err != nil {
		return "", err
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	AfterCommit([]hooks.Event{event})
	return oldKey, nil
}
