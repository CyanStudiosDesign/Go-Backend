package db

import (
	"encoding/json"
	"net/url"
	"testing"
)

func TestWriteValueValidation(t *testing.T) {
	for _, tc := range []struct {
		kind  string
		value any
		valid bool
	}{
		{"integer", json.Number("12"), true}, {"integer", json.Number("1.2"), false}, {"integer", "12", false},
		{"integer", json.Number("2147483648"), false}, {"bigint", json.Number("9223372036854775807"), true},
		{"boolean", true, true}, {"boolean", "true", false}, {"uuid", "not-a-uuid", false},
		{"uuid", "5dca1d4a-e5b7-44d2-93af-88c6a600c676", true}, {"text", map[string]any{}, false},
		{"date", "2026-02-30", false}, {"date", "2026-12-10", true}, {"numeric", json.Number("2.75"), true},
	} {
		_, err := checkedValue(fieldSpec{name: "test", kind: tc.kind}, tc.value)
		if (err == nil) != tc.valid {
			t.Errorf("%s %v: %v", tc.kind, tc.value, err)
		}
	}
}

func TestPaginationBoundsAndLikeEscaping(t *testing.T) {
	for _, text := range []string{"0", "-1", "201", "1;DROP TABLE notes", "x"} {
		if _, err := positiveOption(url.Values{"perPage": {text}}, "perPage", 50, 200); err == nil {
			t.Errorf("accepted %q", text)
		}
	}
	if got := escapeLike(`10%_\`); got != `10\%\_\\` {
		t.Fatalf("unexpected LIKE escaping: %s", got)
	}
}
