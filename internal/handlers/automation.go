package handlers

import (
	"encoding/json"
	"fmt"
	"github.com/CyanStudiosDesign/Go-Backend/internal/auth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/automation"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/jobs"
	"github.com/lib/pq"
	"net/http"
	"strconv"
	"time"
)

func AutomationRoutes(mux *http.ServeMux, admin *auth.Service) {
	mux.Handle("GET /admin/job-handlers", admin.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { httpx.WriteJSON(w, 200, jobs.Names()) })))
	handle := func(pattern string, f http.HandlerFunc) { mux.Handle(pattern, admin.RequireAuth(f)) }
	handle("GET /admin/integrations", func(w http.ResponseWriter, r *http.Request) {
		writeQuery(w, r, "SELECT id,name,enabled,collection,array_to_json(events) AS events,kind,config,interval_seconds,next_run,cron_expression,timezone FROM cyan_integrations ORDER BY id")
	})
	save := func(w http.ResponseWriter, r *http.Request) {
		var v automation.Integration
		if !httpx.ReadJSON(w, r, &v) {
			return
		}
		if err := automation.Validate(v); err != nil {
			handleError(w, fmt.Errorf("%w: %v", db.ErrInvalid, err))
			return
		}
		if v.Collection != "" {
			if _, err := db.GetColumns(v.Collection); err != nil {
				handleError(w, err)
				return
			}
		}
		if v.Timezone == "" {
			v.Timezone = "UTC"
		}
		if v.Cron != "" {
			next, err := automation.NextCron(v.Cron, v.Timezone, time.Now())
			if err != nil {
				handleError(w, db.ErrInvalid)
				return
			}
			v.NextRun = &next
		}
		raw, _ := json.Marshal(v.Config)
		var id int64
		var err error
		if r.PathValue("id") == "" {
			err = db.DB().QueryRowContext(r.Context(), `INSERT INTO cyan_integrations(name,enabled,collection,events,kind,config,interval_seconds,next_run,cron_expression,timezone) VALUES($1,$2,$3,$4,$5,$6,$7,CASE WHEN $8::timestamptz IS NOT NULL THEN $8::timestamptz WHEN $7>0 THEN now()+$7*interval '1 second' ELSE NULL END,$9,$10) RETURNING id`, v.Name, v.Enabled, v.Collection, pq.Array(v.Events), v.Kind, string(raw), v.Interval, v.NextRun, v.Cron, v.Timezone).Scan(&id)
		} else {
			id, err = strconv.ParseInt(r.PathValue("id"), 10, 64)
			if err == nil {
				_, err = db.DB().ExecContext(r.Context(), `UPDATE cyan_integrations SET name=$2,enabled=$3,collection=$4,events=$5,kind=$6,config=$7,interval_seconds=$8,next_run=CASE WHEN $9::timestamptz IS NOT NULL THEN $9::timestamptz WHEN $8>0 THEN now()+$8*interval '1 second' ELSE NULL END,cron_expression=$10,timezone=$11 WHERE id=$1`, id, v.Name, v.Enabled, v.Collection, pq.Array(v.Events), v.Kind, string(raw), v.Interval, v.NextRun, v.Cron, v.Timezone)
			}
		}
		if err != nil {
			handleError(w, err)
			return
		}
		httpx.WriteJSON(w, 200, map[string]any{"id": id})
	}
	handle("POST /admin/integrations", save)
	handle("PUT /admin/integrations/{id}", save)
	handle("DELETE /admin/integrations/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, err := db.DB().ExecContext(r.Context(), "DELETE FROM cyan_integrations WHERE id=$1", r.PathValue("id"))
		writeResult(w, err)
	})
	handle("POST /admin/integrations/{id}/run", func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if !httpx.ReadJSON(w, r, &payload) {
			return
		}
		raw, _ := json.Marshal(payload)
		_, err := db.DB().ExecContext(r.Context(), "INSERT INTO cyan_jobs(integration_id,payload) SELECT id,$2 FROM cyan_integrations WHERE id=$1 AND enabled", r.PathValue("id"), string(raw))
		writeResult(w, err)
	})
	handle("GET /admin/jobs", func(w http.ResponseWriter, r *http.Request) {
		writeQuery(w, r, `SELECT j.id,j.integration_id,i.name,j.status,j.attempts,j.available_at,j.last_error,j.created_at FROM cyan_jobs j JOIN cyan_integrations i ON i.id=j.integration_id ORDER BY j.id DESC LIMIT 100`)
	})
	handle("POST /admin/jobs/{id}/retry", func(w http.ResponseWriter, r *http.Request) {
		_, err := db.DB().ExecContext(r.Context(), "UPDATE cyan_jobs SET status='pending',attempts=0,last_error='',available_at=now(),locked_until=NULL WHERE id=$1 AND status='failed'", r.PathValue("id"))
		writeResult(w, err)
	})
}
