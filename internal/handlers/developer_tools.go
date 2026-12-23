package handlers

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CyanStudiosDesign/Go-Backend/internal/auth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"github.com/lib/pq"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func DeveloperTools(mux *http.ServeMux, admin *auth.Service) {
	handle := func(pattern string, f http.HandlerFunc) {
		mux.Handle(pattern, admin.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			actor := "admin"
			if c, e := r.Cookie(auth.CookieName); e == nil {
				if u, e := admin.Validate(r.Context(), c.Value); e == nil {
					actor = fmt.Sprintf("admin:%d", u.ID)
				}
			}
			ctx := context.WithValue(r.Context(), currentAccessKey, access{Admin: true})
			f(w, r.WithContext(db.WithScope(ctx, db.Scope{Admin: true, Actor: actor})))
		})))
	}
	handle("POST /admin/sql", func(w http.ResponseWriter, r *http.Request) {
		var v struct {
			SQL        string `json:"sql"`
			AllowWrite bool   `json:"allow_write"`
		}
		if !httpx.ReadJSON(w, r, &v) {
			return
		}
		result, err := db.ExecuteSQL(r.Context(), v.SQL, v.AllowWrite)
		if err != nil {
			var sqlErr *pq.Error
			if errors.As(err, &sqlErr) {
				httpx.WriteJSON(w, 400, map[string]any{"error": sqlErr.Message, "code": string(sqlErr.Code)})
				return
			}
			handleError(w, err)
			return
		}
		httpx.WriteJSON(w, 200, result)
	})
	handle("POST /admin/collections/{collection}/csv", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 5<<20)
		reader := csv.NewReader(r.Body)
		header, err := reader.Read()
		if err != nil {
			httpx.WriteError(w, 400, "CSV header is required")
			return
		}
		records := [][]string{}
		for {
			row, e := reader.Read()
			if e == io.EOF {
				break
			}
			if e != nil || len(records) >= 1000 {
				httpx.WriteError(w, 400, "CSV must be valid and contain at most 1000 records")
				return
			}
			records = append(records, row)
		}
		values, err := db.ParseCSV(r.PathValue("collection"), header, records)
		if err != nil {
			handleError(w, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		r = r.WithContext(ctx)
		tx, err := db.BeginRecords(ctx)
		if err != nil {
			handleError(w, err)
			return
		}
		defer tx.Rollback()
		state := &mutation{limit: 1000}
		for _, v := range values {
			if _, err = state.apply(tx, r, "create", 0, v, 0); err != nil {
				handleError(w, err)
				return
			}
		}
		if err = tx.Commit(); err != nil {
			handleError(w, err)
			return
		}
		db.AfterCommit(state.events)
		httpx.WriteJSON(w, 201, map[string]int{"imported": len(values)})
	})
	handle("POST /admin/collections/{collection}/json", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
		var request struct {
			Mode     string           `json:"mode"`
			Conflict []string         `json:"conflict"`
			Records  []map[string]any `json:"records"`
		}
		if !httpx.ReadJSON(w, r, &request) { return }
		if len(request.Records) == 0 || len(request.Records) > 5000 { httpx.WriteError(w, 400, "records must contain between 1 and 5000 items"); return }
		if request.Mode == "" { request.Mode = "insert" }
		if request.Mode != "insert" && request.Mode != "upsert" { httpx.WriteError(w, 400, "mode must be insert or upsert"); return }
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second); defer cancel(); r = r.WithContext(ctx)
		tx, err := db.BeginRecords(ctx); if err != nil { handleError(w, err); return }; defer tx.Rollback()
		state := &mutation{limit: 5000}; imported := 0; updated := 0
		for _, values := range request.Records {
			operation, id := "create", 0
			if request.Mode == "upsert" {
				if len(request.Conflict) == 0 { handleError(w, fmt.Errorf("%w: conflict columns are required for upsert", db.ErrInvalid)); return }
				if err = db.UniqueConflict(r.PathValue("collection"), request.Conflict); err != nil { handleError(w, err); return }
				id, err = db.LockConflict(ctx, tx, r.PathValue("collection"), request.Conflict, values)
				if err != nil { handleError(w, err); return }
				if id > 0 { operation = "update" }
			}
			if _, err = state.apply(tx, r, operation, id, values, 0); err != nil { handleError(w, err); return }
			if operation == "update" { updated++ } else { imported++ }
		}
		if err = tx.Commit(); err != nil { handleError(w, err); return }; db.AfterCommit(state.events)
		httpx.WriteJSON(w, 201, map[string]int{"imported": imported, "updated": updated})
	})
	handle("GET /admin/collections/{collection}/csv", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		columns, rows, err := db.ExportRows(ctx, r.PathValue("collection"))
		if err != nil {
			handleError(w, err)
			return
		}
		sanitizeRows(r.PathValue("collection"), rows)
		names := []string{}
		for _, name := range columns {
			if name != "password_hash" {
				names = append(names, name)
			}
		}
		var out bytes.Buffer
		writer := csv.NewWriter(&out)
		_ = writer.Write(names)
		for _, row := range rows {
			record := []string{}
			for _, name := range names {
				value, ok := row[name]
				text := `\N`
				if ok && value != nil {
					switch v := value.(type) {
					case map[string]any, []any:
						b, _ := json.Marshal(v)
						text = string(b)
					case string:
						text = v
						if strings.HasPrefix(text, `\`) {
							text = `\` + text
						}
					case time.Time:
						text = v.Format(time.RFC3339Nano)
					default:
						text = fmt.Sprint(v)
					}
					_, numericError := strconv.ParseFloat(text, 64)
					if numericError != nil && r.URL.Query().Get("raw") != "true" && strings.ContainsAny(strings.TrimLeft(text, " \t\r\n")[:min(1, len(strings.TrimLeft(text, " \t\r\n")))], "=+-@") {
						text = "'" + text
					}
				}
				record = append(record, text)
			}
			_ = writer.Write(record)
			if out.Len() > 10<<20 {
				httpx.WriteError(w, 400, "CSV export exceeds 10 MiB")
				return
			}
		}
		writer.Flush()
		if err = writer.Error(); err != nil {
			handleError(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="records.csv"`)
		_, _ = w.Write(out.Bytes())
	})
}
