package handlers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CyanStudiosDesign/Go-Backend/internal/auth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/hooks"
	"net/http"
	"strconv"
	"strings"
)

func PlatformRoutes(mux *http.ServeMux, admin *auth.Service) {
	handle := func(pattern string, f http.HandlerFunc) {
		mux.Handle(pattern, admin.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			actor := "admin"
			if cookie, err := r.Cookie(auth.CookieName); err == nil {
				if user, err := admin.Validate(r.Context(), cookie.Value); err == nil {
					actor = fmt.Sprintf("admin:%d", user.ID)
				}
			}
			f(w, r.WithContext(db.WithScope(r.Context(), db.Scope{Admin: true, Actor: actor})))
		})))
	}
	handle("GET /admin/roles", func(w http.ResponseWriter, r *http.Request) {
		writeQuery(w, r, "SELECT id,name FROM cyan_roles ORDER BY name")
	})
	handle("POST /admin/roles", func(w http.ResponseWriter, r *http.Request) {
		var v struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		if !httpx.ReadJSON(w, r, &v) {
			return
		}
		if v.ID == "public" || v.ID == "authenticated" || v.ID == "admin" || len(v.Name) < 1 || len(v.Name) > 100 {
			handleError(w, db.ErrInvalid)
			return
		}
		tx, err := db.BeginMetadata(r.Context())
		if err != nil {
			handleError(w, err)
			return
		}
		defer tx.Rollback()
		_, err = tx.ExecContext(r.Context(), "INSERT INTO cyan_roles(id,name) VALUES($1,$2) ON CONFLICT(id) DO UPDATE SET name=excluded.name", v.ID, v.Name)
		if err == nil {
			err = tx.Commit()
		}
		writeResult(w, err)
	})
	handle("DELETE /admin/roles/{role}", func(w http.ResponseWriter, r *http.Request) {
		tx, err := db.BeginMetadata(r.Context())
		if err != nil {
			handleError(w, err)
			return
		}
		defer tx.Rollback()
		role := r.PathValue("role")
		if role == "public" || role == "authenticated" || role == "admin" {
			handleError(w, db.ErrInvalid)
			return
		}
		_, err = tx.Exec(`INSERT INTO cyan_policies(table_name,role_id,operation,mode,column_name)
          SELECT DISTINCT p.table_name,'public','read','none','' FROM cyan_policies p WHERE p.role_id=$1
          AND NOT EXISTS(SELECT 1 FROM cyan_policies other WHERE other.table_name=p.table_name AND other.role_id<>$1)
          ON CONFLICT DO NOTHING`, role)
		if err != nil {
			handleError(w, err)
			return
		}
		_, err = tx.Exec("DELETE FROM cyan_policies WHERE role_id=$1", r.PathValue("role"))
		if err == nil {
			_, err = tx.Exec("DELETE FROM cyan_roles WHERE id=$1", r.PathValue("role"))
		}
		if err == nil {
			err = tx.Commit()
		}
		writeResult(w, err)
	})
	handle("GET /admin/memberships", func(w http.ResponseWriter, r *http.Request) {
		writeQuery(w, r, `SELECT m.user_id,m.role_id,m.scope,u.email FROM cyan_memberships m JOIN auth_users u ON u.id=m.user_id WHERE ($1='' OR u.email ILIKE '%'||$1||'%') ORDER BY u.email,m.role_id,m.scope LIMIT 500`, r.URL.Query().Get("q"))
	})
	membership := func(remove bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var v struct {
				User  string `json:"user_id"`
				Role  string `json:"role_id"`
				Scope string `json:"scope"`
			}
			if !httpx.ReadJSON(w, r, &v) {
				return
			}
			if len(v.Scope) > 200 {
				handleError(w, db.ErrInvalid)
				return
			}
			query := "INSERT INTO cyan_memberships(user_id,role_id,scope) VALUES($1,$2,$3) ON CONFLICT DO NOTHING"
			if remove {
				query = "DELETE FROM cyan_memberships WHERE user_id=$1 AND role_id=$2 AND scope=$3"
			}
			_, err := db.DB().ExecContext(r.Context(), query, v.User, v.Role, v.Scope)
			writeResult(w, err)
		}
	}
	handle("POST /admin/memberships", membership(false))
	handle("DELETE /admin/memberships", membership(true))
	handle("GET /admin/audit", func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page < 1 {
			page = 1
		}
		if page > 1000000 {
			handleError(w, db.ErrInvalid)
			return
		}
		writeQuery(w, r, "SELECT id,table_name,record_id,operation,actor,before_data,after_data,created_at FROM cyan_audit WHERE ($1='' OR table_name=$1) ORDER BY id DESC LIMIT 50 OFFSET $2", r.URL.Query().Get("collection"), (page-1)*50)
	})
	handle("GET /admin/audit/{id}", auditDetail)
	handle("POST /admin/audit/{id}/restore", auditRestore)
}
func platformSchemaRoutes(mux *http.ServeMux) {
 mux.HandleFunc("GET /tables/{name}/primary-key",func(w http.ResponseWriter,r *http.Request){keys,err:=db.PrimaryKey(r.PathValue("name"));if err!=nil{handleError(w,err);return};httpx.WriteJSON(w,200,map[string]any{"columns":keys})})
 mux.HandleFunc("PUT /tables/{name}/primary-key",func(w http.ResponseWriter,r *http.Request){var v struct{Columns []string `json:"columns"`};if !httpx.ReadJSON(w,r,&v){return};writeResult(w,db.SetPrimaryKey(r.PathValue("name"),v.Columns))})

	mux.HandleFunc("POST /tables/junctions", func(w http.ResponseWriter, r *http.Request) {
		var v db.Junction
		if !httpx.ReadJSON(w, r, &v) {
			return
		}
		writeResult(w, db.CreateJunction(v))
	})

	mux.HandleFunc("GET /tables/{name}/relationships", func(w http.ResponseWriter, r *http.Request) {
		items, err := db.Relationships(r.PathValue("name"))
		if err != nil {
			handleError(w, err)
			return
		}
		httpx.WriteJSON(w, 200, items)
	})
	mux.HandleFunc("GET /tables/{name}/policies", func(w http.ResponseWriter, r *http.Request) {
		items, err := db.Policies(r.PathValue("name"))
		if err != nil {
			handleError(w, err)
			return
		}
		httpx.WriteJSON(w, 200, items)
	})
	mux.HandleFunc("PUT /tables/{name}/policies", func(w http.ResponseWriter, r *http.Request) {
		var items []db.Policy
		if !httpx.ReadJSON(w, r, &items) {
			return
		}
		writeResult(w, db.SavePolicies(r.PathValue("name"), items))
	})
	mux.HandleFunc("GET /tables/{name}/validations", func(w http.ResponseWriter, r *http.Request) {
		items, err := db.Validations(r.PathValue("name"))
		if err != nil {
			handleError(w, err)
			return
		}
		httpx.WriteJSON(w, 200, items)
	})
	mux.HandleFunc("PUT /tables/{name}/validations/{column}", func(w http.ResponseWriter, r *http.Request) {
		var v db.Validation
		if !httpx.ReadJSON(w, r, &v) {
			return
		}
		writeResult(w, db.SaveValidation(r.PathValue("name"), r.PathValue("column"), v))
	})
}
func writeResult(w http.ResponseWriter, err error) {
	if err != nil {
		handleError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]string{"message": "saved"})
}
func queryMaps(rows *sql.Rows) ([]map[string]any, error) {
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	items := []map[string]any{}
	for rows.Next() {
		values := make([]any, len(columns))
		ptr := make([]any, len(columns))
		for i := range values {
			ptr[i] = &values[i]
		}
		if err = rows.Scan(ptr...); err != nil {
			return nil, err
		}
		item := map[string]any{}
		for i, column := range columns {
			value := values[i]
			if raw, ok := value.([]byte); ok {
				var decoded any
				if json.Unmarshal(raw, &decoded) == nil {
					value = decoded
				} else {
					value = string(raw)
				}
			}
			item[column] = value
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
func writeQuery(w http.ResponseWriter, r *http.Request, query string, args ...any) {
	rows, err := db.DB().QueryContext(r.Context(), query, args...)
	if err != nil {
		handleError(w, err)
		return
	}
	items, err := queryMaps(rows)
	if err != nil {
		handleError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, items)
}
func auditEntry(r *http.Request) (map[string]any, error) {
	rows, err := db.DB().QueryContext(r.Context(), "SELECT * FROM cyan_audit WHERE id=$1", r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	items, err := queryMaps(rows)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, db.ErrNotFound
	}
	return items[0], nil
}
func auditDetail(w http.ResponseWriter, r *http.Request) {
	entry, err := auditEntry(r)
	if err != nil {
		handleError(w, err)
		return
	}
	if entry["relation_oid"] == nil {
		httpx.WriteJSON(w, 200, map[string]any{"entry": entry, "latest_id": 0})
		return
	}
	var latest int64
	err = db.DB().QueryRowContext(r.Context(), "SELECT max(id) FROM cyan_audit WHERE relation_oid=$1 AND record_id=$2", entry["relation_oid"], entry["record_id"]).Scan(&latest)
	if err != nil {
		handleError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"entry": entry, "latest_id": latest})
}
func auditRestore(w http.ResponseWriter, r *http.Request) {
	var v struct {
		Target   string `json:"target"`
		Expected int64  `json:"expected_latest_id"`
	}
	if !httpx.ReadJSON(w, r, &v) {
		return
	}
	if v.Target != "before" && v.Target != "after" || v.Expected < 1 {
		handleError(w, db.ErrInvalid)
		return
	}
	entry, err := auditEntry(r)
	if err != nil {
		handleError(w, err)
		return
	}
	var table string
	if entry["relation_oid"] == nil {
		handleError(w, fmt.Errorf("%w: this historical collection identity is unavailable", db.ErrInvalid))
		return
	}
	err = db.DB().QueryRowContext(r.Context(), "SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE c.oid=$1 AND n.nspname='public'", entry["relation_oid"]).Scan(&table)
	if err != nil {
		handleError(w, fmt.Errorf("%w: original collection no longer exists", db.ErrInvalid))
		return
	}
	snapshot, ok := entry[v.Target+"_data"].(map[string]any)
	if !ok {
		handleError(w, fmt.Errorf("%w: selected snapshot is empty", db.ErrInvalid))
		return
	}
	columns, err := db.GetColumns(table)
	if err != nil {
		handleError(w, err)
		return
	}
	values := map[string]any{}
	for _, column := range columns {
		if column.Name == "id" || column.File != nil || strings.EqualFold(column.Type, "FILE") {
			continue
		}
		if value, ok := snapshot[column.Name]; ok {
			values[column.Name] = value
		}
	}
	id, _ := strconv.Atoi(fmt.Sprint(entry["record_id"]))
	tx, err := db.BeginMetadata(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	defer tx.Rollback()
	var found int
	operation := "update"
	err = tx.QueryRowContext(r.Context(), "SELECT id FROM "+safeIdentifier(table)+" WHERE id=$1 FOR UPDATE", id).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		operation = "create"
	} else if err != nil {
		handleError(w, err)
		return
	}
	var latest int64
	if err = tx.QueryRow("SELECT max(id) FROM cyan_audit WHERE relation_oid=$1 AND record_id=$2", entry["relation_oid"], id).Scan(&latest); err != nil {
		handleError(w, err)
		return
	}
	if latest != v.Expected {
		httpx.WriteError(w, 409, "record changed since preview; reload audit details")
		return
	}
	_, keys, event, err := db.MutateRecord(r.Context(), tx, table, operation, id, values, "", nil)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		handleError(w, err)
		return
	}
	removeStoredFiles(r, keys)
	db.AfterCommit([]hooks.Event{event})
	httpx.WriteJSON(w, 200, map[string]any{"id": id, "message": "record snapshot restored; file bytes are not restored"})
}
