package db

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestMembershipScopeUsesEveryBoundParameter(t *testing.T) {
	ctx := WithScope(context.Background(), Scope{User: "user", Policies: []Policy{{Role: "editor", Operation: "read", Mode: "member", Column: "team_id"}, {Role: "editor", Operation: "read", Mode: "owner", Column: "owner_id"}}})
	args := []any{}
	predicate := ScopePredicate(ctx, "read", &args)
	for i := range args {
		if !strings.Contains(predicate, fmt.Sprintf("$%d", i+1)) {
			t.Fatalf("unused bound argument %d in %s", i+1, predicate)
		}
	}
	if !strings.Contains(predicate, `__cyan_row."team_id"`) || !strings.Contains(predicate, "cm.scope<>''") {
		t.Fatal("membership must be correlated and scoped")
	}
	denied := WithScope(context.Background(), Scope{Policies: []Policy{{Role: "public", Operation: "read", Mode: "none"}}})
	if ScopePredicate(denied, "read", &args) != "FALSE" {
		t.Fatal("explicit denial must not revive legacy permissions")
	}
}
func TestValueRules(t *testing.T) {
	min, max := float64(1), float64(10)
	length := 3
	if checkRule("qty", "NaN", Validation{Min: &min}) == nil {
		t.Fatal("range accepted non-finite value")
	}
	if checkRule("qty", 11, Validation{Min: &min, Max: &max}) == nil {
		t.Fatal("range accepted invalid value")
	}
	if checkRule("qty", 10, Validation{GreaterThan: &max}) == nil {
		t.Fatal("exclusive bound accepted equality")
	}
	if checkRule("title", "ab", Validation{MinLength: &length}) == nil {
		t.Fatal("length accepted invalid text")
	}
	if checkRule("code", "abc", Validation{Pattern: "^[A-Z]+$"}) == nil {
		t.Fatal("pattern accepted invalid text")
	}
	if err := checkRule("qty", DefaultValue{}, Validation{Min: &min}); err != nil {
		t.Fatal("default should be checked on resolved row")
	}
}
