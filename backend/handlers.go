package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/lib/pq"
)

type CreateTableRequest struct {
	Name    string   `json:"name"`
	Columns []Column `json:"columns"`
}

type AddColumnsRequest struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Columns []Column `json:"columns"`
}

type RelationshipRequest struct {
	Column          string `json:"column"`
	ReferenceTable  string `json:"reference_table"`
	ReferenceColumn string `json:"reference_column"`
}

func HealthHandler(
	w http.ResponseWriter,
	_ *http.Request,
) {
	if err := db.Ping(); err != nil {
		writeError(
			w,
			http.StatusInternalServerError,
			"database is not connected",
		)
		return
	}

	writeJSON(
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
	tables, err := GetTables()
	if err != nil {
		handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, tables)
}

func CreateTableHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	var request CreateTableRequest

	if !readJSON(w, r, &request) {
		return
	}

	if request.Name == "" || len(request.Columns) == 0 {
		writeError(
			w,
			http.StatusBadRequest,
			"table name and at least one column are required",
		)
		return
	}

	if err := CreateTable(request.Name, request.Columns); err != nil {
		handleError(w, err)
		return
	}

	writeJSON(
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

	if err := DropTable(name); err != nil {
		handleError(w, err)
		return
	}

	writeJSON(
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
	columns, err := GetColumns(r.PathValue("name"))
	if err != nil {
		handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, columns)
}

func AddColumnsHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	var request AddColumnsRequest

	if !readJSON(w, r, &request) {
		return
	}

	// This also accepts one column as:
	// {"name":"email","type":"TEXT"}
	if len(request.Columns) == 0 && request.Name != "" {
		request.Columns = []Column{
			{
				Name: request.Name,
				Type: request.Type,
			},
		}
	}

	if err := AddColumns(
		r.PathValue("name"),
		request.Columns,
	); err != nil {
		handleError(w, err)
		return
	}

	writeJSON(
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
	var column Column

	if !readJSON(w, r, &column) {
		return
	}

	if column.Name == "" && column.Type == "" {
		writeError(
			w,
			http.StatusBadRequest,
			"new column name or type is required",
		)
		return
	}

	err := UpdateColumn(
		r.PathValue("name"),
		r.PathValue("column"),
		column,
	)
	if err != nil {
		handleError(w, err)
		return
	}

	writeJSON(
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

	if !readJSON(w, r, &request) {
		return
	}

	if request.Column == "" ||
		request.ReferenceTable == "" ||
		request.ReferenceColumn == "" {
		writeError(
			w,
			http.StatusBadRequest,
			"all relationship fields are required",
		)
		return
	}

	err := AddForeignKey(
		r.PathValue("name"),
		request.Column,
		request.ReferenceTable,
		request.ReferenceColumn,
	)
	if err != nil {
		handleError(w, err)
		return
	}

	writeJSON(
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
	rows, err := GetRows(r.PathValue("collection"))
	if err != nil {
		handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, rows)
}

func GetRowHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, ok := requestID(w, r)
	if !ok {
		return
	}

	row, err := GetRowByID(
		r.PathValue("collection"),
		id,
	)
	if err != nil {
		handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, row)
}

func AddRowHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	values := make(map[string]any)

	if !readJSON(w, r, &values) {
		return
	}

	id, err := AddRow(
		r.PathValue("collection"),
		values,
	)
	if err != nil {
		handleError(w, err)
		return
	}

	writeJSON(
		w,
		http.StatusCreated,
		map[string]any{
			"message": "row created",
			"id":      id,
		},
	)
}

func UpdateRowHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, ok := requestID(w, r)
	if !ok {
		return
	}

	values := make(map[string]any)

	if !readJSON(w, r, &values) {
		return
	}

	err := UpdateRow(
		r.PathValue("collection"),
		id,
		values,
	)
	if err != nil {
		handleError(w, err)
		return
	}

	writeJSON(
		w,
		http.StatusOK,
		map[string]any{
			"message": "row updated",
			"id":      id,
		},
	)
}

func DeleteRowHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, ok := requestID(w, r)
	if !ok {
		return
	}

	err := DeleteRow(
		r.PathValue("collection"),
		id,
	)
	if err != nil {
		handleError(w, err)
		return
	}

	writeJSON(
		w,
		http.StatusOK,
		map[string]any{
			"message": "row deleted",
			"id":      id,
		},
	)
}

func requestID(
	w http.ResponseWriter,
	r *http.Request,
) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))

	if err != nil || id < 1 {
		writeError(
			w,
			http.StatusBadRequest,
			"id must be a positive number",
		)
		return 0, false
	}

	return id, true
}

func readJSON(
	w http.ResponseWriter,
	r *http.Request,
	destination any,
) bool {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(destination); err != nil {
		writeError(
			w,
			http.StatusBadRequest,
			"invalid JSON body",
		)
		return false
	}

	return true
}

func handleError(
	w http.ResponseWriter,
	err error,
) {
	if errors.Is(err, ErrInvalid) {
		writeError(
			w,
			http.StatusBadRequest,
			err.Error(),
		)
		return
	}

	if errors.Is(err, ErrNotFound) {
		writeError(
			w,
			http.StatusNotFound,
			"table, column, or row not found",
		)
		return
	}

	var pqError *pq.Error

	if errors.As(err, &pqError) {
		switch pqError.Code {
		case "22P02", "23502":
			writeError(
				w,
				http.StatusBadRequest,
				"value does not match the column type",
			)

		case "42P01", "42703":
			writeError(
				w,
				http.StatusNotFound,
				"table or column not found",
			)

		case "42P07",
			"42701",
			"42710",
			"42830",
			"23505",
			"23503":
			writeError(
				w,
				http.StatusConflict,
				"database conflict",
			)

		default:
			writeError(
				w,
				http.StatusInternalServerError,
				"database operation failed",
			)
		}

		return
	}

	writeError(
		w,
		http.StatusInternalServerError,
		"unexpected server error",
	)
}

func writeJSON(
	w http.ResponseWriter,
	status int,
	value any,
) {
	w.Header().Set(
		"Content-Type",
		"application/json",
	)

	w.WriteHeader(status)

	_ = json.NewEncoder(w).Encode(value)
}

func writeError(
	w http.ResponseWriter,
	status int,
	message string,
) {
	writeJSON(
		w,
		status,
		map[string]string{
			"error": message,
		},
	)
}
