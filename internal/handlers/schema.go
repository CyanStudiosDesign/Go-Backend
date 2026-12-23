package handlers

import (
	"encoding/json"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"io"
	"net/http"
	"fmt"
	"strings"
)

func readSchema(r *http.Request) (db.Schema, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 10<<20))
	if err != nil { return db.Schema{}, err }
	var document map[string]any
	if err = json.Unmarshal(raw, &document); err != nil { return db.Schema{}, fmt.Errorf("%w: invalid schema JSON", db.ErrInvalid) }
	if _, ok := document["schemaVersion"]; ok && document["version"] == nil { document["version"] = 1 }
	if value, ok := document["collections"].([]any); ok {
		for _, item := range value {
			collection, ok := item.(map[string]any); if !ok { continue }
			if primary, ok := collection["primaryKey"].(map[string]any); ok {
				if columns, ok := primary["columns"].([]any); ok { collection["primary_key"] = columns }
				if _, exists := collection["columns"]; !exists { collection["columns"] = []any{} }
				if columns, ok := primary["columns"].([]any); ok {
					found := map[string]bool{}
					for _, raw := range collection["columns"].([]any) { if c, ok := raw.(map[string]any); ok { if n, ok := c["name"].(string); ok { found[n] = true } } }
					for _, raw := range columns { if name, ok := raw.(string); ok && !found[name] { typ := primary["type"]; if typ == nil { typ = "UUID" }; col := map[string]any{"name": name, "type": typ}; if generated, ok := primary["generated"]; ok { if strings.EqualFold(fmt.Sprint(generated), "identity") { col["generated"] = "identity" } else { col["default"] = generated } }; collection["columns"] = append(collection["columns"].([]any), col) } }
				}
				delete(collection, "primaryKey")
			}
			if columns, ok := collection["columns"].([]any); ok {
				for _, item := range columns {
					column, ok := item.(map[string]any); if !ok { continue }
					if typ, ok := column["type"].(string); ok {
						column["type"] = normalizeSchemaType(typ, column["config"])
					}
					if value, ok := column["default"]; ok { column["default"] = fmt.Sprint(value) }
					if ref, ok := column["references"].(map[string]any); ok {
						constraints, _ := collection["constraints"].([]any)
						name := fmt.Sprintf("%s_%s_fk", collection["name"], column["name"])
						constraints = append(constraints, map[string]any{"name": name, "kind": "foreign_key", "columns": []any{column["name"]}, "reference_table": ref["collection"], "reference_columns": ref["columns"], "on_delete": ref["onDelete"], "on_update": ref["onUpdate"]})
						collection["constraints"] = constraints; delete(column, "references")
					}
				}
			}
			if foreign, ok := collection["foreign_keys"].([]any); ok {
				constraints, _ := collection["constraints"].([]any)
				for _, item := range foreign { if fk, ok := item.(map[string]any); ok { ref, _ := fk["references"].(map[string]any); constraints = append(constraints, map[string]any{"name": fmt.Sprintf("%s_fk_%d", collection["name"], len(constraints)+1), "kind": "foreign_key", "columns": fk["columns"], "reference_table": ref["collection"], "reference_columns": ref["columns"], "on_delete": fk["on_delete"], "on_update": fk["on_update"]}) } }
				collection["constraints"] = constraints; delete(collection, "foreign_keys")
			}
			if constraints, ok := collection["constraints"].([]any); ok { for _, item := range constraints { if c, ok := item.(map[string]any); ok { if kind, ok := c["type"]; ok { c["kind"] = kind; delete(c, "type") }; if ref, ok := c["references"].(map[string]any); ok { c["reference_table"], c["reference_columns"] = ref["collection"], ref["columns"]; delete(c, "references") } } } }
			if permissions, ok := collection["permissions"]; ok { if _, exists := collection["policies"]; !exists { collection["policies"] = permissions }; delete(collection, "permissions") }
		}
	}
	encoded, _ := json.Marshal(document)
	var schema db.Schema
	if err = json.Unmarshal(encoded, &schema); err != nil { return db.Schema{}, fmt.Errorf("%w: unsupported schema field", db.ErrInvalid) }
	if schema.Version == 0 { schema.Version = 1 }
	return schema, nil
}

func effectiveSchema(incoming db.Schema, replace bool) (db.Schema, error) {
	if replace { return incoming, nil }
	current, err := db.ExportSchema(); if err != nil { return incoming, err }
	byName := map[string]db.CollectionSchema{}
	for _, c := range current.Collections { byName[c.Name] = c }
	for _, c := range incoming.Collections { byName[c.Name] = c }
	merged := incoming; merged.Collections = make([]db.CollectionSchema, 0, len(byName))
	for _, c := range current.Collections { if next, ok := byName[c.Name]; ok { merged.Collections = append(merged.Collections, next); delete(byName, c.Name) } }
	for _, c := range incoming.Collections { if _, ok := byName[c.Name]; ok { merged.Collections = append(merged.Collections, c); delete(byName, c.Name) } }
	if incoming.Roles == nil { merged.Roles = current.Roles }
	return merged, nil
}

func normalizeSchemaType(typ string, config any) string {
	t := strings.ToUpper(strings.TrimSpace(typ)); switch t { case "STRING": t = "TEXT"; case "DECIMAL": t = "NUMERIC"; case "DATETIME": t = "TIMESTAMPTZ" }
	if cfg, ok := config.(map[string]any); ok { if length, ok := cfg["length"]; ok && (t == "VARCHAR" || t == "CHAR") { return fmt.Sprintf("%s(%v)", t, length) }; if precision, ok := cfg["precision"]; ok && t == "NUMERIC" { if scale, ok := cfg["scale"]; ok { return fmt.Sprintf("NUMERIC(%v,%v)", precision, scale) }; return fmt.Sprintf("NUMERIC(%v)", precision) } }
	return t
}

// These endpoints are mounted on the authenticated schema router. They accept
// a schema plan, never arbitrary SQL, and reuse the regular diff/apply engine.
func aiSchemaPlan(w http.ResponseWriter, r *http.Request) {
	var schema db.Schema
	var err error
	schema, err = readSchema(r)
	if err != nil { handleError(w, err); return }
	if schema.Version == 0 {
		schema.Version = 1
	}
	schema, err = effectiveSchema(schema, r.URL.Query().Get("replace") == "true"); if err != nil { handleError(w, err); return }
	plan, err := db.DiffSchema(schema)
	if err != nil {
		handleError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, plan)
}

func aiSchemaValidate(w http.ResponseWriter, r *http.Request) {
	var schema db.Schema
	var err error
	schema, err = readSchema(r)
	if err != nil { handleError(w, err); return }
	if schema.Version == 0 {
		schema.Version = 1
	}
	schema, err = effectiveSchema(schema, r.URL.Query().Get("replace") == "true"); if err != nil { handleError(w, err); return }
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
		Schema           json.RawMessage `json:"schema"`
		CurrentHash      string    `json:"current_hash"`
		AllowDestructive bool `json:"allow_destructive"`
	}
	if err := httpx.ReadJSON(w, r, &request); err == false { return }
	if len(request.Schema) == 0 { handleError(w, fmt.Errorf("%w: schema is required", db.ErrInvalid)); return }
	// Normalize the nested schema document through the same compatibility path as planning.
	var raw http.Request = *r; raw.Body = io.NopCloser(strings.NewReader(string(request.Schema)))
	schema, err := readSchema(&raw); if err != nil { handleError(w, err); return }
	schema, err = effectiveSchema(schema, r.URL.Query().Get("replace") == "true"); if err != nil { handleError(w, err); return }
	plan, keys, err := db.ApplySchema(schema, request.CurrentHash, request.AllowDestructive)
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
