package db

import (
	"fmt"
	"sort"
	"strings"
)

// Filter objects combine field predicates with AND. $and/$or contain nonempty
// arrays of filter objects; every branch is checked against hidden fields.
func filterSQL(node any, specs map[string]fieldSpec, hidden map[string]bool, bind func(any) string, depth int, budget *int) (string, error) {
	object, ok := node.(map[string]any)
	if !ok || len(object) == 0 || depth > 5 {
		return "", ErrInvalid
	}
	keys := make([]string, 0, len(object))
	for k := range object {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	terms := []string{}
	for _, key := range keys {
		*budget--
		if *budget < 0 {
			return "", fmt.Errorf("%w: filter exceeds 100 nodes", ErrInvalid)
		}
		if key == "$and" || key == "$or" {
			children, ok := object[key].([]any)
			if !ok || len(children) == 0 || len(children) > 50 {
				return "", ErrInvalid
			}
			parts := []string{}
			for _, child := range children {
				part, err := filterSQL(child, specs, hidden, bind, depth+1, budget)
				if err != nil {
					return "", err
				}
				parts = append(parts, part)
			}
			join := " AND "
			if key == "$or" {
				join = " OR "
			}
			terms = append(terms, "("+strings.Join(parts, join)+")")
			continue
		}
		f, ok := specs[key]
		ops, valid := object[key].(map[string]any)
		if !ok || !valid || hidden[key] || key == "password_hash" || len(ops) == 0 || len(ops) > 6 {
			return "", fmt.Errorf("%w: invalid or inaccessible filter field", ErrInvalid)
		}
		names := []string{}
		for op := range ops {
			names = append(names, op)
		}
		sort.Strings(names)
		for _, op := range names {
			value := ops[op]
			column := quote(key)
			*budget--
			if *budget < 0 {
				return "", ErrInvalid
			}
			switch op {
			case "isnull":
				yes, ok := value.(bool)
				if !ok {
					return "", ErrInvalid
				}
				suffix := " IS NULL"
				if !yes {
					suffix = " IS NOT NULL"
				}
				terms = append(terms, column+suffix)
			case "contains", "starts_with", "ends_with":
				text, ok := value.(string)
				if !ok || (f.kind != "text" && f.kind != "character varying") {
					return "", ErrInvalid
				}
				text = escapeLike(text)
				if op != "starts_with" {
					text = "%" + text
				}
				if op != "ends_with" {
					text += "%"
				}
				terms = append(terms, column+" ILIKE "+bind(text))
			case "in", "not_in":
				list, ok := value.([]any)
				if !ok || len(list) == 0 || len(list) > 100 {
					return "", ErrInvalid
				}
				params := []string{}
				for _, v := range list {
					if v == nil {
						return "", ErrInvalid
					}
					checked, err := checkedValue(f, v)
					if err != nil {
						return "", err
					}
					params = append(params, bind(checked))
				}
				operator := " IN "
				if op == "not_in" {
					operator = " NOT IN "
				}
				terms = append(terms, column+operator+"("+strings.Join(params, ",")+")")
			default:
				operator, ok := map[string]string{"eq": "=", "ne": "<>", "gt": ">", "gte": ">=", "lt": "<", "lte": "<="}[op]
				if !ok || value == nil {
					return "", ErrInvalid
				}
				checked, err := checkedValue(f, value)
				if err != nil {
					return "", err
				}
				terms = append(terms, column+" "+operator+" "+bind(checked))
			}
		}
	}
	return "(" + strings.Join(terms, " AND ") + ")", nil
}
