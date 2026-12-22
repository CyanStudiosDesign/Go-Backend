package handlers

import (
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"net/http"
)

// These endpoints are mounted on the authenticated schema router. They accept
// a schema plan, never arbitrary SQL, and reuse the regular diff/apply engine.
func aiSchemaPlan(w http.ResponseWriter, r *http.Request) {
	var schema db.Schema
	if !httpx.ReadJSON(w, r, &schema) {
		return
	}
	if schema.Version == 0 {
		schema.Version = 1
	}
	plan, err := db.DiffSchema(schema)
	if err != nil {
		handleError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, plan)
}

func aiSchemaValidate(w http.ResponseWriter, r *http.Request) {
	var schema db.Schema
	if !httpx.ReadJSON(w, r, &schema) {
		return
	}
	if schema.Version == 0 {
		schema.Version = 1
	}
	plan, err := db.DiffSchema(schema)
	if err != nil {
		handleError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{
		"valid":       true,
		"current_hash": plan.CurrentHash,
		"warnings":    plan.Warnings,
	})
}

func aiSchemaApply(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Schema           db.Schema `json:"schema"`
		CurrentHash      string    `json:"current_hash"`
		AllowDestructive bool `json:"allow_destructive"`
	}
	if !httpx.ReadJSON(w, r, &request) {
		return
	}
	if request.Schema.Version == 0 {
		request.Schema.Version = 1
	}
	plan, keys, err := db.ApplySchema(request.Schema, request.CurrentHash, request.AllowDestructive)
	if err != nil {
		handleError(w, err)
		return
	}
	removeStoredFiles(r, keys)
	httpx.WriteJSON(w, 200, plan)
}

func RenameTableHandler(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Name string `json:"name"`
	}
	if !httpx.ReadJSON(w, r, &request) {
		return
	}
	if err := db.RenameTable(r.PathValue("name"), request.Name); err != nil {
		handleError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]string{"name": request.Name})
}
func DeleteColumnHandler(w http.ResponseWriter, r *http.Request) {
	keys, err := db.DeleteColumn(r.PathValue("name"), r.PathValue("column"))
	if err != nil {
		handleError(w, err)
		return
	}
	removeStoredFiles(r, keys)
	httpx.WriteJSON(w, 200, map[string]string{"message": "column deleted"})
}
func GetIndexesHandler(w http.ResponseWriter, r *http.Request) {
	items, err := db.GetIndexes(r.PathValue("name"))
	if err != nil {
		handleError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, items)
}
func CreateIndexHandler(w http.ResponseWriter, r *http.Request) {
	var item db.Index
	if !httpx.ReadJSON(w, r, &item) {
		return
	}
	if item.Primary || item.Constraint || item.Definition != "" {
		httpx.WriteError(w, 400, "create indexes with name, columns, and unique only")
		return
	}
	if err := db.CreateIndex(r.PathValue("name"), item); err != nil {
		handleError(w, err)
		return
	}
	httpx.WriteJSON(w, 201, item)
}
func DeleteIndexHandler(w http.ResponseWriter, r *http.Request) {
	if err := db.DeleteIndex(r.PathValue("name"), r.PathValue("index")); err != nil {
		handleError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]string{"message": "index deleted"})
}

func advancedSchemaRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /tables/{name}/constraints", func(w http.ResponseWriter, r *http.Request) {
		items, err := db.GetConstraints(r.PathValue("name"))
		if err != nil {
			handleError(w, err)
			return
		}
		httpx.WriteJSON(w, 200, items)
	})
	save := func(w http.ResponseWriter, r *http.Request) {
		var c db.Constraint
		if !httpx.ReadJSON(w, r, &c) {
			return
		}
		if c.Definition != "" {
			httpx.WriteError(w, 400, "use structured constraint fields, not SQL definitions")
			return
		}
		if err := db.SetConstraint(r.PathValue("name"), r.PathValue("constraint"), c); err != nil {
			handleError(w, err)
			return
		}
		httpx.WriteJSON(w, 200, c)
	}
	mux.HandleFunc("POST /tables/{name}/constraints", save)
	mux.HandleFunc("PUT /tables/{name}/constraints/{constraint}", save)
	mux.HandleFunc("DELETE /tables/{name}/constraints/{constraint}", func(w http.ResponseWriter, r *http.Request) {
		if err := db.DeleteConstraint(r.PathValue("name"), r.PathValue("constraint")); err != nil {
			handleError(w, err)
			return
		}
		httpx.WriteJSON(w, 200, map[string]bool{"deleted": true})
	})
	mux.HandleFunc("GET /tables/schema", func(w http.ResponseWriter, r *http.Request) {
		s, err := db.ExportSchema()
		if err != nil {
			handleError(w, err)
			return
		}
		httpx.WriteJSON(w, 200, s)
	})
	mux.HandleFunc("POST /tables/schema/diff", func(w http.ResponseWriter, r *http.Request) {
		var s db.Schema
		if !httpx.ReadJSON(w, r, &s) {
			return
		}
		p, err := db.DiffSchema(s)
		if err != nil {
			handleError(w, err)
			return
		}
		httpx.WriteJSON(w, 200, p)
	})
	mux.HandleFunc("POST /tables/schema/apply", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Schema           db.Schema `json:"schema"`
			CurrentHash      string    `json:"current_hash"`
			AllowDestructive bool      `json:"allow_destructive"`
		}
		if !httpx.ReadJSON(w, r, &request) {
			return
		}
		p, keys, err := db.ApplySchema(request.Schema, request.CurrentHash, request.AllowDestructive)
		if err != nil {
			handleError(w, err)
			return
		}
		removeStoredFiles(r, keys)
		httpx.WriteJSON(w, 200, p)
	})
}
