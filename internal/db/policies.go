package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/hooks"
	"strings"
	"time"
)

type Policy struct {
	specs     map[string]fieldSpec
	Condition map[string]any `json:"condition,omitempty"`
	Role      string         `json:"role"`
	Operation string         `json:"operation"`
	Mode      string         `json:"mode"`
	Column    string         `json:"column,omitempty"`
}
type Scope struct {
	Admin    bool
	User     string
	Policies []Policy
	Actor    string
}
type scopeKey struct{}

func WithScope(ctx context.Context, s Scope) context.Context {
	return context.WithValue(ctx, scopeKey{}, s)
}
func CurrentScope(ctx context.Context) Scope { s, _ := ctx.Value(scopeKey{}).(Scope); return s }
func Policies(table string) ([]Policy, error) {
	rows, err := db.Query(`SELECT role_id,operation,mode,column_name,condition FROM cyan_policies WHERE table_name=$1 ORDER BY role_id,operation`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Policy{}
	for rows.Next() {
		var p Policy
		var raw []byte
		if err = rows.Scan(&p.Role, &p.Operation, &p.Mode, &p.Column, &raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &p.Condition); err != nil {
			return nil, err
		}
		items = append(items, p)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	specs, err := fields(table)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].specs = specs
	}
	return items, nil
}
func SavePolicies(table string, items []Policy) error {
	if len(items) == 0 {
		items = []Policy{{Role: "public", Operation: "read", Mode: "none"}}
	}
	specs, err := fields(table)
	if err != nil {
		return err
	}
	if len(items) > 400 {
		return ErrInvalid
	}
	tx, err := schemaTx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	seen := map[string]bool{}
	for _, p := range items {
		if err := validateCondition(specs, p.Condition); err != nil {
			return err
		}
		key := p.Role + ":" + p.Operation
		if seen[key] {
			return ErrInvalid
		}
		seen[key] = true
		if p.Operation != "create" && p.Operation != "read" && p.Operation != "update" && p.Operation != "delete" {
			return ErrInvalid
		}
		if p.Role != "public" && p.Role != "authenticated" {
			var exists bool
			if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM cyan_roles WHERE id=$1)", p.Role).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return ErrInvalid
			}
		}
		switch p.Mode {
		case "none", "all":
			if p.Column != "" {
				return ErrInvalid
			}
		case "owner", "member":
			if _, ok := specs[p.Column]; !ok || p.Column == "id" {
				return fmt.Errorf("%w: valid scope column required", ErrInvalid)
			}
			if p.Mode == "owner" {
				kind := specs[p.Column].kind
				if kind != "uuid" && kind != "text" && kind != "character varying" {
					return fmt.Errorf("%w: owner requires a UUID or text column", ErrInvalid)
				}
			}
			if p.Role == "public" {
				return fmt.Errorf("%w: public cannot use identity scoped access", ErrInvalid)
			}
		default:
			return ErrInvalid
		}
	}
	if _, err = tx.Exec("DELETE FROM cyan_policies WHERE table_name=$1", table); err != nil {
		return err
	}
	for _, p := range items {
		raw, _ := json.Marshal(p.Condition)
		if p.Condition == nil {
			raw = []byte("{}")
		}
		if _, err = tx.Exec("INSERT INTO cyan_policies(table_name,role_id,operation,mode,column_name,condition) VALUES($1,$2,$3,$4,$5,$6)", table, p.Role, p.Operation, p.Mode, p.Column, string(raw)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ScopePredicate uses bound values and server-validated column identifiers only.
// Scoped role memberships never grant a global 'all' or 'owner' policy.
func ScopePredicate(ctx context.Context, operation string, args *[]any) string {
	s := CurrentScope(ctx)
	if s.Admin || s.Policies == nil {
		return "TRUE"
	}
	bind := func(v any) string { *args = append(*args, v); return fmt.Sprintf("$%d", len(*args)) }
	terms := []string{}
	for _, p := range s.Policies {
		if p.Operation != operation || p.Mode == "none" {
			continue
		}
		role := "FALSE"
		if p.Role == "public" {
			role = "TRUE"
		} else if s.User != "" {
			if p.Role == "authenticated" {
				role = "TRUE"
			} else if p.Mode != "member" {
				role = "EXISTS(SELECT 1 FROM cyan_memberships cm WHERE cm.user_id=" + bind(s.User) + "::uuid AND cm.role_id=" + bind(p.Role) + " AND cm.scope='')"
			}
		}
		start := len(terms)
		switch p.Mode {
		case "all":
			terms = append(terms, role)
		case "owner":
			if s.User != "" {
				terms = append(terms, "("+role+" AND "+"__cyan_row."+quote(p.Column)+"::text="+bind(s.User)+")")
			}
		case "member":
			if s.User != "" {
				member := "EXISTS(SELECT 1 FROM cyan_memberships cm WHERE cm.user_id=" + bind(s.User) + "::uuid AND cm.scope<>'' AND cm.scope=" + "__cyan_row." + quote(p.Column) + "::text"
				if p.Role != "authenticated" {
					member += " AND cm.role_id=" + bind(p.Role)
				}
				terms = append(terms, member+")")
			}
		}
		if len(terms) > start && len(p.Condition) > 0 {
			terms[len(terms)-1] = "(" + terms[len(terms)-1] + " AND " + policyCondition(p.Condition, s.User, args, p.specs) + ")"
		}
	}
	if len(terms) == 0 {
		return "FALSE"
	}
	return "(" + strings.Join(terms, " OR ") + ")"
}
func CheckCreateScope(ctx context.Context, tx *sql.Tx, table string, values map[string]any) error {
	return CheckWriteScope(ctx, tx, table, values, "create")
}
func CheckWriteScope(ctx context.Context, tx *sql.Tx, table string, values map[string]any, operation string) error {
	s := CurrentScope(ctx)
	if s.Admin || s.Policies == nil {
		return nil
	}
	// Evaluate against the inserted row (including SQL defaults) inside the same tx.
	args := []any{values["id"]}
	condition := ScopePredicate(ctx, operation, &args)
	var allowed bool
	err := tx.QueryRowContext(ctx, "SELECT "+condition+" FROM "+tableSQL(table)+" AS __cyan_row WHERE id=$1", args...).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return fmt.Errorf("%w: record is outside the permitted membership/owner scope", ErrForbidden)
	}
	return nil
}
func GetRowScoped(ctx context.Context, table string, id int, operation string, ownership ...any) (map[string]any, error) {
	if err := writableTable(table); err != nil {
		return nil, err
	}
	args := []any{id}
	predicate := ScopePredicate(ctx, operation, &args)
	if len(ownership) == 2 {
		column, ok := ownership[0].(string)
		if !ok {
			return nil, ErrInvalid
		}
		if column != "" {
			if err := validateIdentifier(column); err != nil {
				return nil, err
			}
			args = append(args, ownership[1])
			predicate += " AND " + quote(column) + fmt.Sprintf("=$%d", len(args))
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := TransactionPool().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	event := hooks.Event{Collection: table, Operation: "read", ID: id, Actor: CurrentScope(ctx).Actor, Values: map[string]any{}}
	if err = hooks.RunBefore(ctx, tx, &event); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	rows, err := tx.QueryContext(ctx, "SELECT * FROM "+tableSQL(table)+" AS __cyan_row WHERE id=$1 AND "+predicate, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items, err := scanRows(rows)
	rows.Close()
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, ErrNotFound
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	event.After = items[0]
	AfterCommit([]hooks.Event{event})
	return items[0], nil
}
