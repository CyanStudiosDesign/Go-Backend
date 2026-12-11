package db

import "testing"

func TestDefaultExpressions(t *testing.T) {
	for _, value := range []string{"0", "-2.5", "true", "NULL", "'hello'", "'it''s fine'::text", "now()", "CURRENT_DATE", "gen_random_uuid()", "'abc'::character varying"} {
		if _, err := safeDefault(value); err != nil {
			t.Errorf("rejected %q: %v", value, err)
		}
	}
	for _, value := range []string{"0; DROP TABLE users", "(SELECT password FROM users)", "'x');SELECT 1--", "pg_sleep(10)", "1::text;DELETE FROM users"} {
		if _, err := safeDefault(value); err == nil {
			t.Errorf("accepted %q", value)
		}
	}
}
