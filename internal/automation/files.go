package automation

import (
	"context"
	"database/sql"
	"encoding/hex"
	"log/slog"
	"os"
	"path/filepath"
)

func collectFiles(ctx context.Context, pool *sql.DB, directory string) {
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT storage_key FROM cyan_file_gc WHERE available_at<=now() ORDER BY created_at LIMIT 100 FOR UPDATE SKIP LOCKED")
	if err != nil {
		return
	}
	keys := []string{}
	for rows.Next() {
		var key string
		if rows.Scan(&key) != nil {
			rows.Close()
			return
		}
		keys = append(keys, key)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return
	}
	for _, key := range keys {
		decoded, invalid := hex.DecodeString(key)
		if invalid != nil || len(decoded) != 16 {
			_, _ = tx.ExecContext(ctx, "DELETE FROM cyan_file_gc WHERE storage_key=$1", key)
			continue
		}
		err = os.Remove(filepath.Join(directory, key))
		if err == nil || os.IsNotExist(err) {
			_, err = tx.ExecContext(ctx, "DELETE FROM cyan_file_gc WHERE storage_key=$1", key)
		} else {
			slog.Error("file cleanup failed; retrying later")
			_, err = tx.ExecContext(ctx, "UPDATE cyan_file_gc SET available_at=now()+interval '1 minute' WHERE storage_key=$1", key)
		}
		if err != nil {
			return
		}
	}
	_ = tx.Commit()
}
