package db

import "fmt"

type FieldPermission struct {
	Column      string `json:"column"`
	Read        string `json:"read"`
	Write       string `json:"write"`
	OwnerColumn string `json:"owner_column,omitempty"`
}

func GetFieldPermissions(table string) ([]FieldPermission, error) {
	if err := writableTable(table); err != nil {
		return nil, err
	}
	rows, err := db.Query("SELECT column_name,read_rule,write_rule,owner_column FROM field_permissions WHERE table_name=$1 ORDER BY column_name", table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []FieldPermission{}
	for rows.Next() {
		var p FieldPermission
		if err = rows.Scan(&p.Column, &p.Read, &p.Write, &p.OwnerColumn); err != nil {
			return nil, err
		}
		items = append(items, p)
	}
	return items, rows.Err()
}
func SetFieldPermission(table string, p FieldPermission) error {
	specs, err := fields(table)
	if err != nil {
		return err
	}
	if _, ok := specs[p.Column]; !ok {
		return ErrNotFound
	}
	if p.Column == "id" || p.Column == "password_hash" {
		return fmt.Errorf("%w: generated/protected fields cannot be configured", ErrInvalid)
	}
	for _, rule := range []string{p.Read, p.Write} {
		switch rule {
		case "inherit", "public", "authenticated", "owner", "admin":
		default:
			return ErrInvalid
		}
	}
	if p.Read == "owner" || p.Write == "owner" {
		if _, ok := specs[p.OwnerColumn]; !ok {
			return fmt.Errorf("%w: valid owner_column required", ErrInvalid)
		}
	} else {
		p.OwnerColumn = ""
	}
	tx, err := schemaTx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`INSERT INTO field_permissions(table_name,column_name,read_rule,write_rule,owner_column) VALUES($1,$2,$3,$4,$5) ON CONFLICT(table_name,column_name) DO UPDATE SET read_rule=excluded.read_rule,write_rule=excluded.write_rule,owner_column=excluded.owner_column`, table, p.Column, p.Read, p.Write, p.OwnerColumn)
	if err != nil {
		return err
	}
	return tx.Commit()
}
