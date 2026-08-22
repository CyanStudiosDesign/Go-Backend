// Package collectionauth includes the end-user authentication HTTP routes.
package collectionauth

import (
	"errors"
	"net/http"
	"time"

	"github.com/lib/pq"

	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
)

func RegisterHandler(w http.ResponseWriter, r *http.Request) {
	fields := make(map[string]any)
	if !httpx.ReadJSON(w, r, &fields) {
		return
	}
	password, ok := fields["password"].(string)
	if !ok || password == "" {
		httpx.WriteError(w, http.StatusBadRequest, "password is required")
		return
	}
	delete(fields, "password")

	id, err := Register(r.PathValue("collection"), fields, password)
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"message": "registered", "id": id})
}

func LoginHandler(w http.ResponseWriter, r *http.Request) {
	request := make(map[string]any)
	if !httpx.ReadJSON(w, r, &request) {
		return
	}
	password, _ := request["password"].(string)
	identity, _ := request["identity"].(string)
	if identity == "" {
		if identityColumn, err := db.GetAuthCollection(r.PathValue("collection")); err == nil {
			identity, _ = request[identityColumn].(string)
		}
	}
	if identity == "" || password == "" {
		httpx.WriteError(w, http.StatusBadRequest, "identity and password are required")
		return
	}

	token, expiresAt, err := Login(r.PathValue("collection"), identity, password)
	if err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"token":      token,
		"expires_at": expiresAt.UTC().Format(time.RFC3339),
	})
}

func LogoutHandler(w http.ResponseWriter, r *http.Request) {
	token := BearerToken(r)
	claims, err := parseToken(token, true)
	if err != nil || claims.TableName != r.PathValue("collection") {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if err := Logout(token); err != nil {
		writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"message": "logged out"})
}

func MeHandler(w http.ResponseWriter, r *http.Request) {
	identity, err := Validate(BearerToken(r))
	if err != nil || identity.TableName != r.PathValue("collection") {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	row, err := db.GetRowByID(identity.TableName, identity.RowID)
	if err != nil {
		writeError(w, err)
		return
	}
	delete(row, "password_hash")
	httpx.WriteJSON(w, http.StatusOK, row)
}

func writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidCredentials), errors.Is(err, ErrUnauthorized):
		httpx.WriteError(w, http.StatusUnauthorized, "invalid credentials or token")
	case errors.Is(err, db.ErrInvalid):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, db.ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "auth collection or row not found")
	default:
		var pqError *pq.Error
		if errors.As(err, &pqError) && pqError.Code == "23505" {
			httpx.WriteError(w, http.StatusConflict, "identity already exists")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "unexpected server error")
	}
}

// Routes registers collection registration, login, logout, and me routes.
func Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/{collection}/auth/register", RegisterHandler)
	mux.HandleFunc("POST /api/{collection}/auth/login", LoginHandler)
	mux.HandleFunc("POST /api/{collection}/auth/logout", LogoutHandler)
	mux.HandleFunc("GET /api/{collection}/auth/me", MeHandler)
}
