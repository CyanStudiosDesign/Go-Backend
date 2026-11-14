// Package permissions stores and validates per-table CRUD permission rules.
package permissions

import (
	"fmt"

	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
)

const (
	RulePublic        = "public"
	RuleAuthenticated = "authenticated"
	RuleOwner         = "owner"
	RuleAdmin         = "admin"
)

var validOperations = map[string]bool{
	"create": true,
	"read":   true,
	"update": true,
	"delete": true,
}

// SetRule validates and upserts a permission for one table operation.
func SetRule(tableName, operation, rule, ownerColumn string) error {
	if !validOperations[operation] {
		return fmt.Errorf("%w: invalid operation %q", db.ErrInvalid, operation)
	}
	if rule != RulePublic && rule != RuleAuthenticated && rule != RuleOwner && rule != RuleAdmin {
		return fmt.Errorf("%w: invalid rule %q", db.ErrInvalid, rule)
	}

	tableExists, err := db.TableHasColumn(tableName, "id")
	if err != nil {
		return err
	}
	if !tableExists {
		return db.ErrNotFound
	}

	if rule == RuleOwner {
		if ownerColumn == "" {
			return fmt.Errorf("%w: owner_column is required for owner rules", db.ErrInvalid)
		}
		exists, err := db.TableHasColumn(tableName, ownerColumn)
		if err != nil {
			return err
		}
		if !exists {
			return db.ErrNotFound
		}
	} else {
		ownerColumn = ""
	}

	return db.SetCollectionRule(tableName, operation, rule, ownerColumn)
}

// GetRule returns one configured rule or db.ErrNotFound.
func GetRule(tableName, operation string) (string, string, error) {
	if !validOperations[operation] {
		return "", "", fmt.Errorf("%w: invalid operation %q", db.ErrInvalid, operation)
	}
	return db.GetCollectionRule(tableName, operation)
}

// HasAnyRules reports whether a table has opted into rule-based access.
func HasAnyRules(tableName string) (bool, error) {
	return db.HasCollectionRules(tableName)
}

// GetRules returns every explicitly configured rule for a table.
func GetRules(tableName string) ([]db.CollectionRule, error) {
	exists, err := db.TableHasColumn(tableName, "id")
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, db.ErrNotFound
	}
	return db.GetCollectionRules(tableName)
}
