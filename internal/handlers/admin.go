package handlers

import (
	"context"
	"github.com/CyanStudiosDesign/Go-Backend/internal/auth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/config"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"github.com/CyanStudiosDesign/Go-Backend/internal/observability"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/extensions"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func AdminOperations(mux *http.ServeMux, admin *auth.Service, cfg *config.Config, logFile string) {
	handle := func(pattern string, handler http.HandlerFunc) { mux.Handle(pattern, admin.RequireAuth(handler)) }
	handle("GET /admin/health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		err := db.DB().PingContext(ctx)
		status := 200
		state := "connected"
		if err != nil {
			status = 503
			state = "disconnected"
		}
		httpx.WriteJSON(w, status, map[string]any{"database": state, "pool": db.DB().Stats(), "mutation_pool": db.TransactionPool().Stats(), "time": time.Now()})
	})
	handle("GET /admin/settings", func(w http.ResponseWriter, r *http.Request) {
		s, err := db.GetProjectSettings()
		if err != nil {
			handleError(w, err)
			return
		}
		httpx.WriteJSON(w, 200, map[string]any{"settings": s, "registered_extensions": extensions.Names(), "runtime": map[string]any{"database_mode": cfg.Mode, "db_max_open": cfg.PoolMaxOpen, "db_max_idle": cfg.PoolMaxIdle, "db_lifetime": cfg.PoolLifetime.String(), "db_idle_time": cfg.PoolIdleTime.String(), "refresh_ttl": cfg.RefreshTTL.String(), "api_rate_limit": cfg.APIRateLimit, "auth_rate_limit": cfg.AuthRateLimit, "rate_window_seconds": cfg.RateWindow.Seconds()}})
	})
	handle("PUT /admin/settings", func(w http.ResponseWriter, r *http.Request) {
		var s db.ProjectSettings
		if !httpx.ReadJSON(w, r, &s) {
			return
		}
		if err := db.SaveProjectSettings(s); err != nil {
			handleError(w, err)
			return
		}
		httpx.WriteJSON(w, 200, s)
	})
	handle("GET /admin/logs", func(w http.ResponseWriter, r *http.Request) {
		items, err := observability.Errors(logFile)
		if err != nil {
			httpx.WriteError(w, 500, "unable to read logs")
			return
		}
		httpx.WriteJSON(w, 200, items)
	})
	handle("GET /admin/files", func(w http.ResponseWriter, r *http.Request) {
		page := 1
		if r.URL.Query().Get("page") != "" {
			var err error
			page, err = strconv.Atoi(r.URL.Query().Get("page"))
			if err != nil || page < 1 || page > 1000000 {
				httpx.WriteError(w, 400, "invalid page")
				return
			}
		}
		search := r.URL.Query().Get("q")
		if len(search) > 200 {
			httpx.WriteError(w, 400, "search too long")
			return
		}
		table := r.URL.Query().Get("collection")
		condition := "WHERE ($1='' OR filename ILIKE '%'||$1||'%') AND ($2='' OR table_name=$2)"
		var count, size int64
		if err := db.DB().QueryRowContext(r.Context(), "SELECT count(*),COALESCE(sum(size_bytes),0) FROM file_objects "+condition, search, table).Scan(&count, &size); err != nil {
			handleError(w, err)
			return
		}
		rows, err := db.DB().QueryContext(r.Context(), "SELECT id,table_name,column_name,record_id,filename,mime_type,size_bytes,created_at FROM file_objects "+condition+" ORDER BY created_at DESC,id LIMIT 50 OFFSET $3", search, table, (page-1)*50)
		if err != nil {
			handleError(w, err)
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var id, table, column, filename, mime string
			var record, size int64
			var created time.Time
			if err = rows.Scan(&id, &table, &column, &record, &filename, &mime, &size, &created); err != nil {
				handleError(w, err)
				return
			}
			items = append(items, map[string]any{"id": id, "collection": table, "column": column, "record_id": record, "filename": filename, "mime_type": mime, "size": size, "created_at": created})
		}
		if err = rows.Err(); err != nil {
			handleError(w, err)
			return
		}
		httpx.WriteJSON(w, 200, map[string]any{"items": items, "page": page, "perPage": 50, "totalItems": count, "totalBytes": size})
	})
	handle("DELETE /admin/files/{file}", func(w http.ResponseWriter, r *http.Request) {
		var table, column string
		var id int64
		if err := db.DB().QueryRowContext(r.Context(), "SELECT table_name,column_name,record_id FROM file_objects WHERE id::text=$1", r.PathValue("file")).Scan(&table, &column, &id); err != nil {
			httpx.WriteError(w, 404, "file not found")
			return
		}
		r.SetPathValue("collection", table)
		r.SetPathValue("column", column)
		r.SetPathValue("id", strconv.FormatInt(id, 10))
		s := fileService{root: cfg.FilesDir}
		s.remove(w, r.WithContext(context.WithValue(r.Context(), currentAccessKey, access{Admin: true})))
	})
}
func Maintenance(admin *auth.Service, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, "/api/auth/") {
			settings, err := db.GetProjectSettings()
			if err != nil {
				httpx.WriteError(w, 503, "settings unavailable")
				return
			}
			if settings.Maintenance {
				if cookie, err := r.Cookie(auth.CookieName); err == nil {
					if _, err = admin.Validate(r.Context(), cookie.Value); err == nil {
						next.ServeHTTP(w, r)
						return
					}
				}
				httpx.WriteError(w, 503, "backend is in maintenance mode")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
