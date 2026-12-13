package handlers

import (
	"github.com/CyanStudiosDesign/Go-Backend/internal/auth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"github.com/CyanStudiosDesign/Go-Backend/internal/projectauth"
	"net/http"
)

func bulkRoute(admin *auth.Service, users *projectauth.Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Operation string        `json:"operation"`
			Items     []db.BulkItem `json:"items"`
		}
		if !httpx.ReadJSON(w, r, &request) {
			return
		}
		switch request.Operation {
		case "create", "read", "update", "delete":
		default:
			httpx.WriteError(w, 400, "operation must be create, read, update, or delete")
			return
		}
		collectionAccess(admin, users, request.Operation, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for i := range request.Items {
				item := &request.Items[i]
				if request.Operation == "create" || request.Operation == "update" {
					if item.Values == nil {
						item.Values = map[string]any{}
					}
					if err := materializeDefaults(item.Values); err != nil {
						handleError(w, err)
						return
					}
					if err := protectOwnership(r, item.Values, request.Operation == "create"); err != nil {
						handleError(w, err)
						return
					}
					if err := writeFields(r, item.Values, request.Operation == "create"); err != nil {
						handleError(w, err)
						return
					}
				}
			}
			ownerColumn, owner := ownerScope(r)
			items, keys, err := db.Bulk(r.Context(), r.PathValue("collection"), request.Operation, request.Items, ownerColumn, owner)
			if err != nil {
				handleError(w, err)
				return
			}
			removeStoredFiles(r, keys)
			if request.Operation == "read" {
				if err = readFields(r, items); err != nil {
					handleError(w, err)
					return
				}
				sanitizeRows(r.PathValue("collection"), items)
			}
			httpx.WriteJSON(w, 200, map[string]any{"operation": request.Operation, "count": len(items), "items": items})
		})).ServeHTTP(w, r)
	})
}
