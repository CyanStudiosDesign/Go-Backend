package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/lib/pq"

	"github.com/CyanStudiosDesign/Go-Backend/internal/auth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/collectionauth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"github.com/CyanStudiosDesign/Go-Backend/internal/permissions"
	"github.com/CyanStudiosDesign/Go-Backend/internal/projectauth"
)

type CreateTableRequest struct {
	Name    string      `json:"name"`
	Columns []db.Column `json:"columns"`
}

type AddColumnsRequest struct {
	Required bool        `json:"required,omitempty"`
	Unique   bool        `json:"unique,omitempty"`
	Default  *string     `json:"default,omitempty"`
	Name     string      `json:"name"`
	Type     string      `json:"type"`
	Columns  []db.Column `json:"columns"`
}

type RelationshipRequest struct {
	Column          string `json:"column"`
	ReferenceTable  string `json:"reference_table"`
	ReferenceColumn string `json:"reference_column"`
}

type EnableAuthRequest struct {
	IdentityColumn string `json:"identity_column"`
}

type SetRuleRequest struct {
	Rule        string `json:"rule"`
	OwnerColumn string `json:"owner_column"`
}

func HealthHandler(
	w http.ResponseWriter,
	_ *http.Request,
) {
	if err := db.Ping(); err != nil {
		httpx.WriteError(
			w,
			http.StatusInternalServerError,
			"database is not connected",
		)
		return
	}

	httpx.WriteJSON(
		w,
		http.StatusOK,
		map[string]string{
			"status":   "ok",
			"database": "connected",
		},
	)
}

func GetTablesHandler(
	w http.ResponseWriter,
	_ *http.Request,
) {
	tables, err := db.GetTables()
	if err != nil {
		handleError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, tables)
}

func CreateTableHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	var request CreateTableRequest

	if !httpx.ReadJSON(w, r, &request) {
		return
	}

	if request.Name == "" || len(request.Columns) == 0 {
		httpx.WriteError(
			w,
			http.StatusBadRequest,
			"table name and at least one column are required",
		)
		return
	}

	if err := db.CreateTable(request.Name, request.Columns); err != nil {
		handleError(w, err)
		return
	}

	httpx.WriteJSON(
		w,
		http.StatusCreated,
		map[string]any{
			"message": "table created",
			"name":    request.Name,
		},
	)
}

func DeleteTableHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	name := r.PathValue("name")

	keys, err := db.DropTable(name)
	if err != nil {
		handleError(w, err)
		return
	}

	removeStoredFiles(r, keys)

	httpx.WriteJSON(
		w,
		http.StatusOK,
		map[string]string{
			"message": "table deleted",
			"name":    name,
		},
	)
}

func GetColumnsHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	columns, err := db.GetColumns(r.PathValue("name"))
	if err != nil {
		handleError(w, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, columns)
}

func AddColumnsHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	var request AddColumnsRequest

	if !httpx.ReadJSON(w, r, &request) {
		return
	}

	// This also accepts one column as:
	// {"name":"email","type":"TEXT"}
	if len(request.Columns) == 0 && request.Name != "" {
		request.Columns = []db.Column{
			{
				Name:     request.Name,
				Type:     request.Type,
				Required: request.Required, Unique: request.Unique, Default: request.Default,
			},
		}
	}

	if err := db.AddColumns(
		r.PathValue("name"),
		request.Columns,
	); err != nil {
		handleError(w, err)
		return
	}

	httpx.WriteJSON(
		w,
		http.StatusCreated,
		map[string]any{
			"message": "columns added",
			"columns": request.Columns,
		},
	)
}

func UpdateColumnHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	var column db.ColumnPatch

	if !httpx.ReadJSON(w, r, &column) {
		return
	}

	if column.Name == "" && column.Type == "" && column.Required == nil && column.Unique == nil && column.Default == nil && !column.DropDefault {
		httpx.WriteError(
			w,
			http.StatusBadRequest,
			"new column name or type is required",
		)
		return
	}

	err := db.PatchColumn(
		r.PathValue("name"),
		r.PathValue("column"),
		column,
	)
	if err != nil {
		handleError(w, err)
		return
	}

	httpx.WriteJSON(
		w,
		http.StatusOK,
		map[string]string{
			"message": "column updated",
		},
	)
}

func CreateRelationshipHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	var request RelationshipRequest

	if !httpx.ReadJSON(w, r, &request) {
		return
	}

	if request.Column == "" ||
		request.ReferenceTable == "" ||
		request.ReferenceColumn == "" {
		httpx.WriteError(
			w,
			http.StatusBadRequest,
			"all relationship fields are required",
		)
		return
	}

	err := db.AddForeignKey(
		r.PathValue("name"),
		request.Column,
		request.ReferenceTable,
		request.ReferenceColumn,
	)
	if err != nil {
		handleError(w, err)
		return
	}

	httpx.WriteJSON(
		w,
		http.StatusCreated,
		map[string]string{
			"message": "relationship created",
		},
	)
}

func GetRowsHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	ownerColumn, owner := ownerScope(r)
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		httpx.WriteError(w, 400, "invalid query string")
		return
	}
	hidden, err := queryHiddenFields(r)
	if err != nil {
		handleError(w, err)
		return
	}
	result, err := db.ListRows(r.Context(), r.PathValue("collection"), query, ownerColumn, owner, hidden)
	if err != nil {
		handleError(w, err)
		return
	}
	if err := expandRows(r, result.Items); err != nil {
		handleError(w, err)
		return
	}
	if err := readFields(r, result.Items); err != nil {
		handleError(w, err)
		return
	}
	sanitizeRows(r.PathValue("collection"), result.Items)
	if err = db.ProjectRows(r.PathValue("collection"), r.URL.Query().Get("select"), result.Items, hidden); err != nil {
		handleError(w, err)
		return
	}
	if result.NextCursor != "" {
		w.Header().Set("X-Next-Cursor", result.NextCursor)
	}
	w.Header().Set("X-Total-Count", strconv.Itoa(result.TotalItems))
	w.Header().Set("X-Page", strconv.Itoa(result.Page))
	w.Header().Set("X-Per-Page", strconv.Itoa(result.PerPage))
	w.Header().Set("X-Total-Pages", strconv.Itoa(result.TotalPages))
	if r.URL.Query().Get("envelope") == "true" {
		httpx.WriteJSON(w, http.StatusOK, result)
	} else {
		httpx.WriteJSON(w, http.StatusOK, result.Items)
	}
}

func GetRowHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, ok := requestID(w, r)
	if !ok {
		return
	}

	ownerColumn, owner := ownerScope(r)
	row, err := db.GetRowScoped(r.Context(), r.PathValue("collection"), id, "read", ownerColumn, owner)
	if err != nil {
		handleError(w, err)
		return
	}
	if !rowOwnedByCaller(r, row) {
		handleError(w, db.ErrNotFound)
		return
	}
	if err := expandRows(r, []map[string]any{row}); err != nil {
		handleError(w, err)
		return
	}
	if err := readFields(r, []map[string]any{row}); err != nil {
		handleError(w, err)
		return
	}
	sanitizeRow(r.PathValue("collection"), row)
	hidden, err := queryHiddenFields(r)
	if err != nil {
		handleError(w, err)
		return
	}
	if err = db.ProjectRows(r.PathValue("collection"), r.URL.Query().Get("select"), []map[string]any{row}, hidden); err != nil {
		handleError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, row)
}

func AddRowHandler(w http.ResponseWriter, r *http.Request)    { writeRecord(w, r, "create") }
func UpdateRowHandler(w http.ResponseWriter, r *http.Request) { writeRecord(w, r, "update") }
func DeleteRowHandler(w http.ResponseWriter, r *http.Request) { writeRecord(w, r, "delete") }

func EnableAuthHandler(w http.ResponseWriter, r *http.Request) {
	var request EnableAuthRequest
	if !httpx.ReadJSON(w, r, &request) {
		return
	}
	if request.IdentityColumn == "" {
		httpx.WriteError(w, http.StatusBadRequest, "identity_column is required")
		return
	}
	if err := collectionauth.EnableAuth(r.PathValue("name"), request.IdentityColumn); err != nil {
		handleError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{
		"message":         "collection auth enabled",
		"identity_column": request.IdentityColumn,
	})
}

func GetAuthStatusHandler(w http.ResponseWriter, r *http.Request) {
	identityColumn, err := db.GetAuthCollection(r.PathValue("name"))
	if err != nil {
		handleError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{
		"identity_column": identityColumn,
	})
}

func SetRuleHandler(w http.ResponseWriter, r *http.Request) {
	var request SetRuleRequest
	if !httpx.ReadJSON(w, r, &request) {
		return
	}
	if err := permissions.SetRule(
		r.PathValue("name"),
		r.PathValue("operation"),
		request.Rule,
		request.OwnerColumn,
	); err != nil {
		handleError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"message": "rule saved"})
}

func GetRulesHandler(w http.ResponseWriter, r *http.Request) {
	rules, err := permissions.GetRules(r.PathValue("name"))
	if err != nil {
		handleError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rules)
}

func targetOwnedByCaller(w http.ResponseWriter, r *http.Request, id int) bool {
	current := accessFromContext(r.Context())
	if current.Rule == "policy" {
		_, err := db.GetRowScoped(r.Context(), r.PathValue("collection"), id, current.Operation)
		if err != nil {
			handleError(w, err)
			return false
		}
		return true
	}
	if current.Rule != permissions.RuleOwner || current.OwnerValue == nil {
		return true
	}
	row, err := db.GetRowByID(r.PathValue("collection"), id)
	if err != nil {
		handleError(w, err)
		return false
	}
	if !rowOwnedByCaller(r, row) {
		handleError(w, db.ErrNotFound)
		return false
	}
	return true
}

func rowOwnedByCaller(r *http.Request, row map[string]any) bool {
	current := accessFromContext(r.Context())
	if current.Rule != permissions.RuleOwner || current.OwnerValue == nil {
		return true
	}
	value, ok := row[current.OwnerColumn]
	if !ok {
		return false
	}
	return fmt.Sprint(value) == fmt.Sprint(current.OwnerValue)
}

func sanitizeRows(_ string, rows []map[string]any) {
	for _, row := range rows {
		delete(row, "password_hash")
	}
}
func sanitizeRow(_ string, row map[string]any) { delete(row, "password_hash") }

func requestID(
	w http.ResponseWriter,
	r *http.Request,
) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))

	if err != nil || id < 1 {
		httpx.WriteError(
			w,
			http.StatusBadRequest,
			"id must be a positive number",
		)
		return 0, false
	}

	return id, true
}

func handleError(
	w http.ResponseWriter,
	err error,
) {
	if errors.Is(err, db.ErrForbidden) {
		httpx.WriteError(w, 403, err.Error())
		return
	}
	if errors.Is(err, context.DeadlineExceeded) {
		httpx.WriteError(w, 504, "query timed out; narrow the query")
		return
	}
	if errors.Is(err, db.ErrInvalid) {
		httpx.WriteError(
			w,
			http.StatusBadRequest,
			err.Error(),
		)
		return
	}

	if errors.Is(err, db.ErrNotFound) {
		httpx.WriteError(
			w,
			http.StatusNotFound,
			"table, column, or row not found",
		)
		return
	}

	var pqError *pq.Error

	if errors.As(err, &pqError) {
		switch pqError.Code {
		case "23514":
			httpx.WriteError(w, 400, "constraint check failed: "+pqError.Constraint)
			return
		case "40P01", "40001", "55P03":
			w.Header().Set("Retry-After", "1")
			httpx.WriteError(w, 409, "concurrent change; retry the complete operation")
			return
		case "57014":
			httpx.WriteError(w, 504, "query timed out; narrow the query")
		case "22P02", "23502", "22001", "22003", "22007", "22008":
			httpx.WriteError(
				w,
				http.StatusBadRequest,
				"value does not match the column type",
			)

		case "42P01", "42703":
			httpx.WriteError(
				w,
				http.StatusNotFound,
				"table or column not found",
			)

		case "2BP01", "55006", "42P07",
			"42701",
			"42710",
			"42830",
			"23505",
			"23503":
			httpx.WriteError(
				w,
				http.StatusConflict,
				"database conflict",
			)

		default:
			httpx.WriteError(
				w,
				http.StatusInternalServerError,
				"database operation failed",
			)
		}

		return
	}

	httpx.WriteError(
		w,
		http.StatusInternalServerError,
		"unexpected server error",
	)
}

// Routes registers every schema-management and generic CRUD route on mux.
// Health is intentionally excluded so callers can decide whether it needs
// auth (it doesn't, in cmd/server).
func SchemaRoutes(mux *http.ServeMux) {
	advancedSchemaRoutes(mux)
	platformSchemaRoutes(mux)
	mux.HandleFunc("GET /tables/{name}/fields", GetFieldPermissionsHandler)
	mux.HandleFunc("PUT /tables/{name}/fields/{column}", SetFieldPermissionHandler)
	mux.HandleFunc("GET /tables", GetTablesHandler)
	mux.HandleFunc("POST /tables", CreateTableHandler)
	mux.HandleFunc("DELETE /tables/{name}", DeleteTableHandler)
	mux.HandleFunc("PATCH /tables/{name}", RenameTableHandler)
	mux.HandleFunc("DELETE /tables/{name}/columns/{column}", DeleteColumnHandler)
	mux.HandleFunc("GET /tables/{name}/indexes", GetIndexesHandler)
	mux.HandleFunc("POST /tables/{name}/indexes", CreateIndexHandler)
	mux.HandleFunc("DELETE /tables/{name}/indexes/{index}", DeleteIndexHandler)

	mux.HandleFunc("GET /tables/{name}/columns", GetColumnsHandler)
	mux.HandleFunc("POST /tables/{name}/columns", AddColumnsHandler)
	mux.HandleFunc("PATCH /tables/{name}/columns/{column}", UpdateColumnHandler)

	mux.HandleFunc("POST /tables/{name}/relationships", CreateRelationshipHandler)
	mux.HandleFunc("POST /tables/{name}/auth", EnableAuthHandler)
	mux.HandleFunc("GET /tables/{name}/auth", GetAuthStatusHandler)
	mux.HandleFunc("PUT /tables/{name}/rules/{operation}", SetRuleHandler)
	mux.HandleFunc("GET /tables/{name}/rules", GetRulesHandler)
	mux.HandleFunc("PUT /tables/{name}/files/{column}", SetFileFieldHandler)
}

func APIRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/{collection}", GetRowsHandler)
	mux.HandleFunc("POST /api/{collection}", AddRowHandler)
	mux.HandleFunc("GET /api/{collection}/{id}", GetRowHandler)
	mux.HandleFunc("PATCH /api/{collection}/{id}", UpdateRowHandler)
	mux.HandleFunc("DELETE /api/{collection}/{id}", DeleteRowHandler)
}

// ProtectedAPIRoutes registers CRUD routes with collection-aware access
// control on each concrete pattern so path parameters are already resolved.
func ProtectedAPIRoutes(mux *http.ServeMux, adminAuth *auth.Service, userAuth *projectauth.Service) {
	mux.Handle("POST /api/{collection}/upsert", withResolver(adminAuth, userAuth, CollectionAccess(adminAuth, userAuth, http.HandlerFunc(UpsertHandler))))
	mux.Handle("POST /api/{collection}/by-key", withResolver(adminAuth, userAuth, http.HandlerFunc(KeyedHandler)))

	mux.Handle("POST /api/{collection}/bulk", withResolver(adminAuth, userAuth, bulkRoute(adminAuth, userAuth)))
	mux.Handle("GET /api/{collection}", withResolver(adminAuth, userAuth, CollectionAccess(adminAuth, userAuth, http.HandlerFunc(GetRowsHandler))))
	mux.Handle("POST /api/{collection}", withResolver(adminAuth, userAuth, CollectionAccess(adminAuth, userAuth, http.HandlerFunc(AddRowHandler))))
	mux.Handle("GET /api/{collection}/{id}", withResolver(adminAuth, userAuth, CollectionAccess(adminAuth, userAuth, http.HandlerFunc(GetRowHandler))))
	mux.Handle("PATCH /api/{collection}/{id}", withResolver(adminAuth, userAuth, CollectionAccess(adminAuth, userAuth, http.HandlerFunc(UpdateRowHandler))))
	mux.Handle("DELETE /api/{collection}/{id}", withResolver(adminAuth, userAuth, CollectionAccess(adminAuth, userAuth, http.HandlerFunc(DeleteRowHandler))))
}

// Routes registers every schema-management and generic CRUD route on mux.
func Routes(mux *http.ServeMux) {
	SchemaRoutes(mux)
	APIRoutes(mux)
}

func ownerScope(r *http.Request) (string, any) {
	current := accessFromContext(r.Context())
	if current.Rule == permissions.RuleOwner {
		return current.OwnerColumn, current.OwnerValue
	}
	return "", nil
}

func protectOwnership(r *http.Request, values map[string]any, creating bool) error {
	current := accessFromContext(r.Context())
	if current.Admin {
		return nil
	}
	if current.Policies != nil {
		owners := map[string]bool{}
		members := map[string]bool{}
		for _, p := range current.Policies {
			if p.Mode == "owner" {
				owners[p.Column] = true
			}
			if p.Mode == "member" {
				members[p.Column] = true
			}
		}
		for column := range owners {
			if _, ok := values[column]; ok {
				return fmt.Errorf("%w: owner fields are assigned by the server", db.ErrInvalid)
			}
			if creating && current.Authenticated {
				values[column] = current.OwnerValue
			}
		}
		if !creating {
			for column := range members {
				if _, ok := values[column]; ok {
					return fmt.Errorf("%w: membership fields cannot be reassigned", db.ErrInvalid)
				}
			}
		}
	}
	rules, err := permissions.GetRules(r.PathValue("collection"))
	if err != nil {
		return err
	}
	for _, rule := range rules {
		if rule.Rule != permissions.RuleOwner {
			continue
		}
		if _, supplied := values[rule.OwnerColumn]; supplied {
			return fmt.Errorf("%w: owner fields are assigned by the server and cannot be submitted", db.ErrInvalid)
		}
	}
	policies, err := db.GetFieldPermissions(r.PathValue("collection"))
	if err != nil {
		return err
	}
	fieldOwners := map[string]bool{}
	for _, p := range policies {
		if p.Read != "owner" && p.Write != "owner" {
			continue
		}
		if fieldOwners[p.OwnerColumn] {
			continue
		}
		fieldOwners[p.OwnerColumn] = true
		if _, supplied := values[p.OwnerColumn]; supplied {
			return fmt.Errorf("%w: field owner columns are assigned by the server", db.ErrInvalid)
		}
		if creating && current.Authenticated {
			values[p.OwnerColumn] = current.OwnerValue
		}
	}
	if creating && current.Rule == permissions.RuleOwner {
		values[current.OwnerColumn] = current.OwnerValue
	}
	return nil
}
