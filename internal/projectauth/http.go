package projectauth

import (
	"errors"
	"net/http"
	"strings"

	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
)

type registerRequest struct {
	Email    string         `json:"email"`
	Password string         `json:"password"`
	Metadata map[string]any `json:"metadata"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type passwordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

type statusRequest struct {
	Status string `json:"status"`
}

type deleteRequest struct {
	Confirm bool `json:"confirm"`
}

func BearerToken(r *http.Request) string {
	parts := strings.Fields(strings.TrimSpace(r.Header.Get("Authorization")))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return parts[1]
}

func (s *Service) registerHandler(w http.ResponseWriter, r *http.Request) {
	var request registerRequest
	if !httpx.ReadJSON(w, r, &request) {
		return
	}
	user, err := s.Register(r.Context(), request.Email, request.Password, request.Metadata)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, user)
}

func (s *Service) loginHandler(w http.ResponseWriter, r *http.Request) {
	var request loginRequest
	if !httpx.ReadJSON(w, r, &request) {
		return
	}
	token, expiresAt, user, err := s.Login(r.Context(), request.Email, request.Password)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	refresh, refreshExpiry, err := s.issueRefresh(r.Context(), token)
	if err != nil {
		_ = s.Logout(r.Context(), token)
		writeAuthError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"access_token":       token,
		"refresh_token":      refresh,
		"refresh_expires_at": refreshExpiry,
		"token_type":         "bearer",
		"expires_at":         expiresAt,
		"user":               user,
	})
}

func (s *Service) meHandler(w http.ResponseWriter, r *http.Request) {
	user, err := s.Validate(r.Context(), BearerToken(r))
	if err != nil {
		writeAuthError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, user)
}

func (s *Service) logoutHandler(w http.ResponseWriter, r *http.Request) {
	if err := s.Logout(r.Context(), BearerToken(r)); err != nil {
		writeAuthError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"message": "logged out"})
}

func (s *Service) passwordHandler(w http.ResponseWriter, r *http.Request) {
	var request passwordRequest
	if !httpx.ReadJSON(w, r, &request) {
		return
	}
	if err := s.ChangePassword(r.Context(), BearerToken(r), request.CurrentPassword, request.NewPassword); err != nil {
		writeAuthError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"message": "password changed"})
}

func (s *Service) ownSessionsHandler(w http.ResponseWriter, r *http.Request) {
	items, err := s.ListOwnSessions(r.Context(), BearerToken(r))
	if err != nil {
		writeAuthError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items)
}

func (s *Service) revokeOwnSessionHandler(w http.ResponseWriter, r *http.Request) {
	if err := s.RevokeOwnSession(r.Context(), BearerToken(r), r.PathValue("id")); err != nil {
		writeAuthError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"message": "session revoked"})
}

func (s *Service) overviewHandler(w http.ResponseWriter, r *http.Request) {
	value, err := s.Overview(r.Context())
	if err != nil {
		writeAuthError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, value)
}

func (s *Service) getSettingsHandler(w http.ResponseWriter, r *http.Request) {
	value, err := s.GetSettings(r.Context())
	if err != nil {
		writeAuthError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, value)
}

func (s *Service) updateSettingsHandler(w http.ResponseWriter, r *http.Request) {
	var request Settings
	if !httpx.ReadJSON(w, r, &request) {
		return
	}
	value, err := s.UpdateSettings(r.Context(), request)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, value)
}

func (s *Service) listUsersHandler(w http.ResponseWriter, r *http.Request) {
	items, err := s.ListUsers(r.Context(), r.URL.Query().Get("q"), r.URL.Query().Get("status"))
	if err != nil {
		writeAuthError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items)
}

func (s *Service) getUserHandler(w http.ResponseWriter, r *http.Request) {
	user, err := s.GetUser(r.Context(), r.PathValue("id"))
	if err != nil {
		writeAuthError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, user)
}

func (s *Service) updateUserHandler(w http.ResponseWriter, r *http.Request) {
	var request statusRequest
	if !httpx.ReadJSON(w, r, &request) {
		return
	}
	user, err := s.SetUserStatus(r.Context(), r.PathValue("id"), request.Status)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, user)
}

func (s *Service) deleteUserHandler(w http.ResponseWriter, r *http.Request) {
	var request deleteRequest
	if !httpx.ReadJSON(w, r, &request) {
		return
	}
	if !request.Confirm {
		httpx.WriteError(w, http.StatusBadRequest, "explicit confirmation is required")
		return
	}
	if err := s.DeleteUser(r.Context(), r.PathValue("id")); err != nil {
		writeAuthError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"message": "user deleted"})
}

func (s *Service) listAdminSessionsHandler(w http.ResponseWriter, r *http.Request) {
	items, err := s.ListSessions(r.Context())
	if err != nil {
		writeAuthError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items)
}

func (s *Service) PublicRoutes(mux *http.ServeMux) {
	s.OAuthRoutes(mux)
	mux.HandleFunc("POST /api/auth/magic/request", s.emailRequestHandler("magic"))
	mux.HandleFunc("POST /api/auth/magic/confirm", s.magicHandler)
	mux.HandleFunc("POST /api/auth/refresh", s.refreshHandler)
	mux.HandleFunc("POST /api/auth/logout-all", s.logoutAllHandler)
	mux.HandleFunc("POST /api/auth/password/reset/request", s.emailRequestHandler("reset"))
	mux.HandleFunc("POST /api/auth/password/reset/confirm", s.emailConfirmHandler("reset"))
	mux.HandleFunc("POST /api/auth/email/verification/request", s.emailRequestHandler("verify"))
	mux.HandleFunc("POST /api/auth/email/verification/confirm", s.emailConfirmHandler("verify"))
	mux.HandleFunc("POST /api/auth/register", s.registerHandler)
	mux.HandleFunc("POST /api/auth/login", s.loginHandler)
	mux.HandleFunc("GET /api/auth/me", s.meHandler)
	mux.HandleFunc("GET /api/auth/memberships", s.membershipsHandler)
	mux.HandleFunc("POST /api/auth/logout", s.logoutHandler)
	mux.HandleFunc("POST /api/auth/password", s.passwordHandler)
	mux.HandleFunc("GET /api/auth/sessions", s.ownSessionsHandler)
	mux.HandleFunc("DELETE /api/auth/sessions/{id}", s.revokeOwnSessionHandler)
}

func (s *Service) AdminRoutes(mux *http.ServeMux, require func(http.Handler) http.Handler) {
	mux.Handle("GET /auth/overview", require(http.HandlerFunc(s.overviewHandler)))
	mux.Handle("GET /auth/config", require(http.HandlerFunc(s.getSettingsHandler)))
	mux.Handle("PUT /auth/config", require(http.HandlerFunc(s.updateSettingsHandler)))
	mux.Handle("GET /auth/users", require(http.HandlerFunc(s.listUsersHandler)))
	mux.Handle("GET /auth/users/{id}", require(http.HandlerFunc(s.getUserHandler)))
	mux.Handle("PATCH /auth/users/{id}", require(http.HandlerFunc(s.updateUserHandler)))
	mux.Handle("DELETE /auth/users/{id}", require(http.HandlerFunc(s.deleteUserHandler)))
	mux.Handle("GET /auth/sessions", require(http.HandlerFunc(s.listAdminSessionsHandler)))
}

func writeAuthError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrEmailUnverified):
		httpx.WriteError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, ErrInvalidCredentials):
		httpx.WriteError(w, http.StatusUnauthorized, "invalid email or password")
	case errors.Is(err, ErrUnauthorized):
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
	case errors.Is(err, ErrUserDisabled):
		httpx.WriteError(w, http.StatusForbidden, "user account is disabled")
	case errors.Is(err, ErrAuthDisabled), errors.Is(err, ErrRegistrationDisabled), errors.Is(err, ErrLoginDisabled):
		httpx.WriteError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, ErrInvalid):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "resource not found")
	case IsUniqueViolation(err):
		httpx.WriteError(w, http.StatusConflict, "email is already registered")
	default:
		httpx.WriteError(w, http.StatusInternalServerError, "unexpected server error")
	}
}

func (s *Service) membershipsHandler(w http.ResponseWriter, r *http.Request) {
	user, err := s.Validate(r.Context(), BearerToken(r))
	if err != nil {
		writeAuthError(w, err)
		return
	}
	rows, err := s.db.QueryContext(r.Context(), "SELECT m.role_id,r.name,m.scope FROM cyan_memberships m JOIN cyan_roles r ON r.id=m.role_id WHERE m.user_id=$1 ORDER BY m.role_id,m.scope", user.ID)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	defer rows.Close()
	items := []map[string]string{}
	for rows.Next() {
		var role, name, scope string
		if err = rows.Scan(&role, &name, &scope); err != nil {
			writeAuthError(w, err)
			return
		}
		items = append(items, map[string]string{"role": role, "name": name, "scope": scope})
	}
	if err = rows.Err(); err != nil {
		writeAuthError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, items)
}
