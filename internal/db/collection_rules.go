// Package db contains all Postgres access for the backend.
package db

import (
	"database/sql"
	"errors"
)

// CollectionRule is a persisted CRUD permission for a table.
type CollectionRule struct {
	Operation   string `json:"operation"`
	Rule        string `json:"rule"`
	OwnerColumn string `json:"owner_column,omitempty"`
}

// TableHasColumn reports whether a public, non-internal table has a column.
func TableHasColumn(tableName, column string) (bool, error) {
	if err := validateIdentifier(tableName); err != nil {
		return false, err
	}
	if err := validateIdentifier(column); err != nil {
		return false, err
	}
	if isInternalTable(tableName) {
		return false, ErrNotFound
	}

	var exists bool
	err := db.QueryRow(`
		SELECT EXISTS (
			SELECT 1
			FROM information_schema.columns
			WHERE table_schema = 'public'
			AND table_name = $1
			AND column_name = $2
		)
	`, tableName, column).Scan(&exists)
	return exists, err
}

// GetAuthCollection returns the configured identity column.
func GetAuthCollection(tableName string) (string, error) {
	if err := validateIdentifier(tableName); err != nil {
		return "", err
	}
	if isInternalTable(tableName) {
		return "", ErrNotFound
	}

	var identityColumn string
	err := db.QueryRow(
		"SELECT identity_column FROM auth_collections WHERE table_name = $1",
		tableName,
	).Scan(&identityColumn)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return identityColumn, err
}

// SetCollectionRule upserts a table operation rule.
func SetCollectionRule(tableName, operation, rule, ownerColumn string) error {
	if err := validateIdentifier(tableName); err != nil {
		return err
	}
	if isInternalTable(tableName) {
		return ErrNotFound
	}

	var owner any
	if ownerColumn != "" {
		if err := validateIdentifier(ownerColumn); err != nil {
			return err
		}
		owner = ownerColumn
	}

	tx, err := schemaTx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`
		INSERT INTO collection_rules (table_name, operation, rule, owner_column)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (table_name, operation) DO UPDATE
		SET rule = EXCLUDED.rule, owner_column = EXCLUDED.owner_column
	`, tableName, operation, rule, owner)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// GetCollectionRule returns one configured table operation rule.
func GetCollectionRule(tableName, operation string) (string, string, error) {
	if err := validateIdentifier(tableName); err != nil {
		return "", "", err
	}
	if isInternalTable(tableName) {
		return "", "", ErrNotFound
	}

	var rule string
	var owner sql.NullString
	err := db.QueryRow(`
		SELECT rule, owner_column
		FROM collection_rules
		WHERE table_name = $1 AND operation = $2
	`, tableName, operation).Scan(&rule, &owner)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrNotFound
	}
	return rule, owner.String, err
}

// HasCollectionRules reports whether a table opted into rule-based access.
func HasCollectionRules(tableName string) (bool, error) {
	if err := validateIdentifier(tableName); err != nil {
		return false, err
	}
	if isInternalTable(tableName) {
		return false, ErrNotFound
	}

	var exists bool
	err := db.QueryRow(
		"SELECT EXISTS(SELECT 1 FROM collection_rules WHERE table_name = $1)",
		tableName,
	).Scan(&exists)
	return exists, err
}

// GetCollectionRules returns every configured rule for a table.
func GetCollectionRules(tableName string) ([]CollectionRule, error) {
	if err := validateIdentifier(tableName); err != nil {
		return nil, err
	}
	if isInternalTable(tableName) {
		return nil, ErrNotFound
	}

	rows, err := db.Query(`
		SELECT operation, rule, owner_column
		FROM collection_rules
		WHERE table_name = $1
		ORDER BY operation
	`, tableName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	rules := make([]CollectionRule, 0)
	for rows.Next() {
		var item CollectionRule
		var owner sql.NullString
		if err := rows.Scan(&item.Operation, &item.Rule, &owner); err != nil {
			return nil, err
		}
		item.OwnerColumn = owner.String
		rules = append(rules, item)
	}
	return rules, rows.Err()
}

// ForeignKeyTarget returns the referenced table for a column, when one exists.
func ForeignKeyTarget(tableName, column string) (string, error) {
	if err := validateIdentifier(tableName); err != nil {
		return "", err
	}
	if err := validateIdentifier(column); err != nil {
		return "", err
	}
	if isInternalTable(tableName) {
		return "", ErrNotFound
	}

	var target string
	err := db.QueryRow(`
		SELECT foreign_table.table_name
		FROM information_schema.table_constraints AS constraint_info
		JOIN information_schema.key_column_usage AS local_column
			ON constraint_info.constraint_name = local_column.constraint_name
			AND constraint_info.constraint_schema = local_column.constraint_schema
		JOIN information_schema.constraint_column_usage AS foreign_table
			ON foreign_table.constraint_name = constraint_info.constraint_name
			AND foreign_table.constraint_schema = constraint_info.constraint_schema
		WHERE constraint_info.constraint_type = 'FOREIGN KEY'
		AND constraint_info.table_schema = 'public'
		AND constraint_info.table_name = $1
		AND local_column.column_name = $2
		LIMIT 1
	`, tableName, column).Scan(&target)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return target, err
}
