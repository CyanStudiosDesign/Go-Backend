package projectauth

import (
	"database/sql"
	"errors"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"net/http"
)

func (s *Service) magicHandler(w http.ResponseWriter, r *http.Request) {
	r = r.WithContext(withAuthEvents(r.Context()))
	var body struct {
		Token string `json:"token"`
	}
	if !httpx.ReadJSON(w, r, &body) {
		return
	}
	if len(body.Token) < 32 || len(body.Token) > 200 {
		writeAuthError(w, ErrUnauthorized)
		return
	}
	settings, err := s.GetSettings(r.Context())
	if err != nil {
		writeAuthError(w, err)
		return
	}
	if !settings.Enabled || !settings.AllowLogin || !settings.AllowPasswordless {
		writeAuthError(w, ErrUnauthorized)
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	defer tx.Rollback()
	var id, redirect string
	err = tx.QueryRowContext(r.Context(), `SELECT u.id,a.redirect_to FROM auth_users u JOIN auth_action_tokens a ON a.user_id=u.id WHERE a.token_hash=$1 AND a.purpose='magic' AND a.expires_at>now() AND u.status='active' FOR UPDATE OF u,a`, tokenHash(body.Token)).Scan(&id, &redirect)
	created := false
	if errors.Is(err, sql.ErrNoRows) && settings.AllowRegistration {
		var email string
		err = tx.QueryRowContext(r.Context(), "SELECT email,redirect_to FROM auth_magic_pending WHERE token_hash=$1 AND expires_at>now() FOR UPDATE", tokenHash(body.Token)).Scan(&email, &redirect)
		if err == nil {
			id, err = randomUUID()
			if err == nil {
				err = beforeAuth(r.Context(), tx, "signup", id, email)
			}
			if err == nil {
				_, err = tx.ExecContext(r.Context(), "INSERT INTO auth_users(id,email,password_hash,email_verified) VALUES($1,$2,'!passwordless',true)", id, email)
			}
			if err == nil {
				_, err = tx.ExecContext(r.Context(), "DELETE FROM auth_magic_pending WHERE token_hash=$1", tokenHash(body.Token))
				created = err == nil
			}
		}
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrUnauthorized
	}
	if err != nil {
		writeAuthError(w, err)
		return
	}
	// Compare against the current allowlist without obtaining another pool connection.
	allowed := false
	for _, u := range settings.RedirectURLs {
		allowed = allowed || redirect == u
	}
	if !allowed || !validRedirect(redirect) {
		writeAuthError(w, ErrUnauthorized)
		return
	}
	if _, err = tx.ExecContext(r.Context(), "DELETE FROM auth_action_tokens WHERE token_hash=$1;", tokenHash(body.Token)); err == nil {
		_, err = tx.ExecContext(r.Context(), "UPDATE auth_users SET email_verified=true WHERE id=$1", id)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		writeAuthError(w, err)
		return
	}
	if created {
		afterAuth(r.Context(), "signup", id, "")
	}
	user, err := s.GetUser(r.Context(), id)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	token, expires, user, err := s.newSession(r.Context(), *user, settings)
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
	httpx.WriteJSON(w, 200, map[string]any{"access_token": token, "refresh_token": refresh, "refresh_expires_at": refreshExpiry, "expires_at": expires, "token_type": "bearer", "user": user, "redirect_to": redirect})
}
