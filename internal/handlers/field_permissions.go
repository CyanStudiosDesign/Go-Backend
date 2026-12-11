package handlers

import (
	"fmt"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"net/http"
)

func GetFieldPermissionsHandler(w http.ResponseWriter, r *http.Request) {
	items, err := db.GetFieldPermissions(r.PathValue("name"))
	if err != nil {
		handleError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, items)
}
func SetFieldPermissionHandler(w http.ResponseWriter, r *http.Request) {
	var p db.FieldPermission
	if !httpx.ReadJSON(w, r, &p) {
		return
	}
	p.Column = r.PathValue("column")
	if err := db.SetFieldPermission(r.PathValue("name"), p); err != nil {
		handleError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, p)
}
func fieldAllowed(a access, rule, owner string, row map[string]any) bool {
	if a.Admin {
		return true
	}
	switch rule {
	case "inherit", "public":
		return true
	case "authenticated":
		return a.Authenticated
	case "owner":
		return a.Authenticated && row[owner] != nil && fmt.Sprint(row[owner]) == fmt.Sprint(a.OwnerValue)
	}
	return false
}
func readFields(r *http.Request, rows []map[string]any) error {
	if accessFromContext(r.Context()).Admin {
		return nil
	}
	policies, err := db.GetFieldPermissions(r.PathValue("collection"))
	if err != nil {
		return err
	}
	for _, row := range rows {
		hidden := []string{}
		for _, p := range policies {
			if !fieldAllowed(accessFromContext(r.Context()), p.Read, p.OwnerColumn, row) {
				hidden = append(hidden, p.Column)
			}
		}
		for _, column := range hidden {
			delete(row, column)
		}
	}
	return nil
}
func writeFields(r *http.Request, values map[string]any, creating bool) error {
	a := accessFromContext(r.Context())
	if a.Admin {
		return nil
	}
	policies, err := db.GetFieldPermissions(r.PathValue("collection"))
	if err != nil {
		return err
	}
	for _, p := range policies {
		if _, ok := values[p.Column]; !ok {
			continue
		}
		allowed := fieldAllowed(a, p.Write, p.OwnerColumn, values)
		if p.Write == "owner" {
			allowed = a.Authenticated && a.Rule == "owner" && a.OwnerColumn == p.OwnerColumn
		}
		if !allowed {
			return fmt.Errorf("%w: field %s is not writable", db.ErrInvalid, p.Column)
		}
	}
	return nil
}
func queryHiddenFields(r *http.Request) (map[string]bool, error) {
	a := accessFromContext(r.Context())
	hidden := map[string]bool{}
	if a.Admin {
		return hidden, nil
	}
	policies, err := db.GetFieldPermissions(r.PathValue("collection"))
	if err != nil {
		return nil, err
	}
	for _, p := range policies {
		allowed := fieldAllowed(a, p.Read, p.OwnerColumn, nil)
		if p.Read == "owner" {
			allowed = a.Authenticated && a.Rule == "owner" && a.OwnerColumn == p.OwnerColumn
		}
		if !allowed {
			hidden[p.Column] = true
		}
	}
	return hidden, nil
}
func checkFileField(w http.ResponseWriter, r *http.Request, write bool) bool {
	a := accessFromContext(r.Context())
	if a.Admin {
		return true
	}
	policies, err := db.GetFieldPermissions(r.PathValue("collection"))
	if err != nil {
		handleError(w, err)
		return false
	}
	for _, p := range policies {
		if p.Column != r.PathValue("column") {
			continue
		}
		rule := p.Read
		if write {
			rule = p.Write
		}
		if rule == "inherit" || rule == "public" {
			return true
		}
		id, ok := requestID(w, r)
		if !ok {
			return false
		}
		row, err := db.GetRowByID(r.PathValue("collection"), id)
		if err != nil {
			handleError(w, err)
			return false
		}
		allowed := fieldAllowed(a, rule, p.OwnerColumn, row)
		if write && rule == "owner" {
			allowed = a.Authenticated && a.Rule == "owner" && a.OwnerColumn == p.OwnerColumn
		}
		if !allowed {
			httpx.WriteError(w, 403, "field access denied")
			return false
		}
	}
	return true
}
