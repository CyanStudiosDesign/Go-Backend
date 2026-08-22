// Package permissions tests validation that does not require Postgres.
package permissions

import (
	"errors"
	"testing"

	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
)

func TestSetRuleRejectsInvalidValuesBeforeDatabaseAccess(t *testing.T) {
	tests := []struct {
		operation string
		rule      string
	}{
		{operation: "list", rule: RulePublic},
		{operation: "read", rule: "private"},
	}
	for _, test := range tests {
		err := SetRule("orders", test.operation, test.rule, "")
		if !errors.Is(err, db.ErrInvalid) {
			t.Fatalf("SetRule(%q, %q) error = %v", test.operation, test.rule, err)
		}
	}
}
