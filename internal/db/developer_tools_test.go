package db

import (
	"strings"
	"testing"
)

func TestSQLStatementBoundaries(t *testing.T) {
	for _, sql := range []string{"SELECT 1; -- trailing comment", "SELECT ';'", "SELECT $$body;body$$", "/* a /* b */ c */ SELECT now()"} {
		if err := SingleSQL(sql); err != nil {
			t.Fatalf("%q: %v", sql, err)
		}
	}
	for _, sql := range []string{"", "-- empty", "COMMIT", "SELECT 1; DELETE FROM x", "SELECT 'unterminated", `SELECT E'\'; COMMIT; --'`} {
		if SingleSQL(sql) == nil {
			t.Fatalf("accepted %q", sql)
		}
	}
}
func TestNestedFiltersProtectEveryBranch(t *testing.T) {
	specs := map[string]fieldSpec{"price": {name: "price", kind: "integer"}, "secret": {name: "secret", kind: "text"}}
	args := []any{}
	bind := func(v any) string { args = append(args, v); return "$x" }
	budget := 100
	predicate, err := filterSQL(map[string]any{"$or": []any{map[string]any{"price": map[string]any{"gte": 1, "lte": 5}}, map[string]any{"price": map[string]any{"eq": 10}}}}, specs, nil, bind, 0, &budget)
	if err != nil || !strings.Contains(predicate, " OR ") || len(args) != 3 {
		t.Fatalf("%s %v", predicate, err)
	}
	budget = 100
	if _, err = filterSQL(map[string]any{"$or": []any{map[string]any{"secret": map[string]any{"eq": "hidden"}}}}, specs, map[string]bool{"secret": true}, bind, 0, &budget); err == nil {
		t.Fatal("hidden branch was queryable")
	}
}
