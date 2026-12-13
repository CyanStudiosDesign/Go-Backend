package db

import (
	"context"
	"testing"
)

func TestConditionalPoliciesFailClosed(t *testing.T) {
	p := Policy{Role: "public", Operation: "read", Mode: "all", Condition: map[string]any{"owner": map[string]any{"eq": "$auth.id"}}}
	args := []any{}
	sql := ScopePredicate(WithScope(context.Background(), Scope{Policies: []Policy{p}}), "read", &args)
	if len(args) != 0 || sql == "TRUE" {
		t.Fatalf("anonymous identity condition leaked: %s", sql)
	}
	p.Condition = map[string]any{"price": map[string]any{"gte": 1, "lte": 10}}
	p.specs = map[string]fieldSpec{"price": {name: "price", kind: "integer"}}
	args = nil
	sql = ScopePredicate(WithScope(context.Background(), Scope{Policies: []Policy{p}}), "read", &args)
	if len(args) != 2 {
		t.Fatalf("condition bindings: %s %#v", sql, args)
	}
}
