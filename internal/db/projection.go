package db

import (
	"fmt"
	"strings"
)

// ProjectRows validates against the schema even for empty results. Hidden fields
// are rejected, rather than letting projection override field-level permissions.
func ProjectRows(table, selection string, rows []map[string]any, hidden map[string]bool) error {
	if selection == "" {
		return nil
	}
	if len(selection) > 2048 {
		return ErrInvalid
	}
	specs, err := fields(table)
	if err != nil {
		return err
	}
	wanted := map[string]bool{"expand": true}
	for _, name := range strings.Split(selection, ",") {
		if _, ok := specs[name]; !ok || hidden[name] || name == "password_hash" || wanted[name] {
			return fmt.Errorf("%w: invalid or inaccessible selected field", ErrInvalid)
		}
		wanted[name] = true
	}
	for _, row := range rows {
		for name := range row {
			if !wanted[name] {
				delete(row, name)
			}
		}
	}
	return nil
}
