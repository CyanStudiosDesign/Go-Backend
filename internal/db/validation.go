package db

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

type Validation struct {
	Min         *float64 `json:"min,omitempty"`
	Max         *float64 `json:"max,omitempty"`
	GreaterThan *float64 `json:"greater_than,omitempty"`
	LessThan    *float64 `json:"less_than,omitempty"`
	MinLength   *int     `json:"min_length,omitempty"`
	MaxLength   *int     `json:"max_length,omitempty"`
	Pattern     string   `json:"pattern,omitempty"`
	OneOf       []any    `json:"one_of,omitempty"`
}

func Validations(table string) (map[string]Validation, error) {
	rows, err := db.Query("SELECT column_name,rules FROM cyan_validations WHERE table_name=$1", table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]Validation{}
	for rows.Next() {
		var column string
		var raw []byte
		var v Validation
		if err = rows.Scan(&column, &raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		result[column] = v
	}
	return result, rows.Err()
}
func SaveValidation(table, column string, v Validation) error {
	specs, err := fields(table)
	if err != nil {
		return err
	}
	spec, ok := specs[column]
	if !ok || column == "id" || column == "password_hash" {
		return ErrInvalid
	}
	if err = validateRuleSpec(spec, v); err != nil {
		return err
	}
	// Validate existing records before activating rules. This is bounded by the
	// schema transaction statement deadline and rejects incompatible datasets.
	tx, err := schemaTx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("LOCK TABLE " + tableSQL(table) + " IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return err
	}
	rows, err := tx.Query("SELECT " + quote(column) + " FROM " + tableSQL(table))
	if err != nil {
		return err
	}
	for rows.Next() {
		var value any
		if err = rows.Scan(&value); err != nil {
			rows.Close()
			return err
		}
		if err = checkRule(column, value, v); err != nil {
			rows.Close()
			return fmt.Errorf("%w: existing records do not satisfy this rule", ErrInvalid)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(v)
	if _, err = tx.Exec("INSERT INTO cyan_validations(table_name,column_name,rules) VALUES($1,$2,$3) ON CONFLICT(table_name,column_name) DO UPDATE SET rules=excluded.rules", table, column, string(raw)); err != nil {
		return err
	}
	return tx.Commit()
}
func checkRule(column string, value any, v Validation) error {
	if _, ok := value.(DefaultValue); ok {
		return nil
	}
	if value == nil {
		return nil
	}
	bad := func(rule string) error { return fmt.Errorf("%w: %s %s", ErrInvalid, column, rule) }
	if v.Min != nil || v.Max != nil || v.GreaterThan != nil || v.LessThan != nil {
		n, err := strconv.ParseFloat(fmt.Sprint(value), 64)
		if b, ok := value.([]byte); ok {
			n, err = strconv.ParseFloat(string(b), 64)
		}
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || v.Min != nil && n < *v.Min || v.Max != nil && n > *v.Max || v.GreaterThan != nil && n <= *v.GreaterThan || v.LessThan != nil && n >= *v.LessThan {
			return bad("is outside the allowed range")
		}
	}
	if b, ok := value.([]byte); ok {
		value = string(b)
	}
	if s, ok := value.(string); ok {
		if v.MinLength != nil && len([]rune(s)) < *v.MinLength || v.MaxLength != nil && len([]rune(s)) > *v.MaxLength {
			return bad("has an invalid length")
		}
		if v.Pattern != "" {
			pattern, err := regexp.Compile(v.Pattern)
			if err != nil || !pattern.MatchString(s) {
				return bad("does not match the required pattern")
			}
		}
	}
	if len(v.OneOf) > 0 {
		found := false
		for _, allowed := range v.OneOf {
			a, _ := json.Marshal(allowed)
			b, _ := json.Marshal(value)
			if string(a) == string(b) || fmt.Sprint(allowed) == fmt.Sprint(value) {
				found = true
			}
		}
		if !found {
			return bad("must be one of the allowed values")
		}
	}
	return nil
}
func ValidateRules(table string, values map[string]any) error {
	rules, err := Validations(table)
	if err != nil {
		return err
	}
	for column, value := range values {
		if v, ok := rules[column]; ok {
			if err = checkRule(column, value, v); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateRuleSpec(spec fieldSpec, v Validation) error {
	var err error
	for _, n := range []*float64{v.Min, v.Max, v.GreaterThan, v.LessThan} {
		if n != nil && (math.IsNaN(*n) || math.IsInf(*n, 0)) {
			return ErrInvalid
		}
	}
	lower, upper := math.Inf(-1), math.Inf(1)
	strictLower, strictUpper := false, false
	if v.Min != nil {
		lower = *v.Min
	}
	if v.Max != nil {
		upper = *v.Max
	}
	if v.GreaterThan != nil && *v.GreaterThan >= lower {
		lower = *v.GreaterThan
		strictLower = true
	}
	if v.LessThan != nil && *v.LessThan <= upper {
		upper = *v.LessThan
		strictUpper = true
	}
	if lower > upper || lower == upper && (strictLower || strictUpper) {
		return fmt.Errorf("%w: range has no allowed values", ErrInvalid)
	}
	if v.Min != nil && v.Max != nil && *v.Min > *v.Max {
		return ErrInvalid
	}
	if v.MinLength != nil && (*v.MinLength < 0 || *v.MinLength > 1000000) || v.MaxLength != nil && (*v.MaxLength < 0 || *v.MaxLength > 1000000) {
		return ErrInvalid
	}
	if v.MinLength != nil && v.MaxLength != nil && *v.MinLength > *v.MaxLength {
		return ErrInvalid
	}
	if len(v.Pattern) > 512 || len(v.OneOf) > 100 {
		return ErrInvalid
	}
	if v.Pattern != "" {
		if _, err = regexp.Compile(v.Pattern); err != nil {
			return fmt.Errorf("%w: invalid regular expression", ErrInvalid)
		}
	}
	numeric := strings.Contains("|smallint|integer|bigint|real|double precision|numeric|", "|"+spec.kind+"|")
	text := spec.kind == "text" || spec.kind == "character varying" || spec.kind == "character"
	if !numeric && (v.Min != nil || v.Max != nil || v.GreaterThan != nil || v.LessThan != nil) {
		return fmt.Errorf("%w: numeric bounds require a number column", ErrInvalid)
	}
	if !text && (v.MinLength != nil || v.MaxLength != nil || v.Pattern != "") {
		return fmt.Errorf("%w: length/pattern rules require text", ErrInvalid)
	}
	if len(v.OneOf) > 0 && !(numeric || text || spec.kind == "boolean" || spec.kind == "uuid") {
		return fmt.Errorf("%w: allowed values require text, number, boolean or UUID columns", ErrInvalid)
	}
	for _, value := range v.OneOf {
		if _, err = checkedValue(spec, value); err != nil {
			return err
		}
	}
	return nil
}
