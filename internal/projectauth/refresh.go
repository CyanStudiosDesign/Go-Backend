package projectauth

import (
	"context"
	"database/sql"
	"errors"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"github.com/golang-jwt/jwt/v5"
	"net/http"
	"time"
)

func (s *Service) ConfigureRefresh(ttl time.Duration) { s.refreshTTL = ttl }
func (s *Service) refreshLifetime() time.Duration {
	if s.refreshTTL > 0 {
		return s.refreshTTL
	}
	return 30 * 24 * time.Hour
}

// A changed signing key invalidates refresh sessions as well as old JWTs.
func (s *Service) EnsureSigningKey(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(851972027)"); err != nil {
		return err
	}
	fingerprint := tokenHash(string(s.secret))
	var previous string
	err = tx.QueryRowContext(ctx, "SELECT fingerprint FROM signing_key_state WHERE id=1 FOR UPDATE").Scan(&previous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if previous != "" && previous != fingerprint {
		if _, err = tx.ExecContext(ctx, "UPDATE auth_sessions SET revoked_at=now() WHERE revoked_at IS NULL; DELETE FROM auth_refresh_tokens; DELETE FROM collection_sessions"); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO signing_key_state(id,fingerprint) VALUES(1,$1) ON CONFLICT(id) DO UPDATE SET fingerprint=excluded.fingerprint", fingerprint); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Service) issueRefresh(ctx context.Context, accessToken string) (string, time.Time, error) {
	claims, err := s.parseToken(accessToken, false)
	if err != nil {
		return "", time.Time{}, err
	}
	token, err := randomToken(32)
	if err != nil {
		return "", time.Time{}, err
	}
	expiry := time.Now().Add(s.refreshLifetime())
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", time.Time{}, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, "UPDATE auth_sessions SET expires_at=GREATEST(expires_at,$2) WHERE id=$1 AND revoked_at IS NULL", claims.ID, expiry)
	if err != nil {
		return "", time.Time{}, err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return "", time.Time{}, ErrUnauthorized
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO auth_refresh_tokens(token_hash,session_id,expires_at) VALUES($1,$2,$3)", tokenHash(token), claims.ID, expiry); err != nil {
		return "", time.Time{}, err
	}
	return token, expiry, tx.Commit()
}
func (s *Service) Refresh(ctx context.Context, token string) (string, time.Time, string, time.Time, error) {
	ctx = withAuthEvents(ctx)
	deny := func(err error) (string, time.Time, string, time.Time, error) {
		return "", time.Time{}, "", time.Time{}, err
	}
	if len(token) < 32 || len(token) > 256 {
		return deny(ErrUnauthorized)
	}
	settings, err := s.GetSettings(ctx)
	if err != nil {
		return deny(err)
	}
	if !settings.Enabled || !settings.AllowLogin {
		return deny(ErrUnauthorized)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return deny(err)
	}
	defer tx.Rollback()
	var session, user, status string
	var expiry, sessionExpiry time.Time
	var used, revoked sql.NullTime
	var verified bool
	err = tx.QueryRowContext(ctx, `SELECT t.session_id,s.user_id,u.status,u.email_verified,t.expires_at,t.used_at,s.revoked_at,s.expires_at FROM auth_refresh_tokens t JOIN auth_sessions s ON s.id=t.session_id JOIN auth_users u ON u.id=s.user_id WHERE t.token_hash=$1 FOR UPDATE OF s,t`, tokenHash(token)).Scan(&session, &user, &status, &verified, &expiry, &used, &revoked, &sessionExpiry)
	if errors.Is(err, sql.ErrNoRows) {
		return deny(ErrUnauthorized)
	}
	if err != nil {
		return deny(err)
	}
	if used.Valid {
		if _, err = tx.ExecContext(ctx, "UPDATE auth_sessions SET revoked_at=now() WHERE id=$1", session); err != nil {
			return deny(err)
		}
		if err = tx.Commit(); err != nil {
			return deny(err)
		}
		return deny(ErrUnauthorized)
	}
	if revoked.Valid || status != StatusActive || time.Now().After(expiry) || time.Now().After(sessionExpiry) || (settings.RequireEmailVerification && !verified) {
		return deny(ErrUnauthorized)
	}
	if err = beforeAuth(ctx, tx, "refresh", user, ""); err != nil {
		return deny(err)
	}
	next, err := randomToken(32)
	if err != nil {
		return deny(err)
	}
	now := time.Now()
	accessExpiry := now.Add(time.Duration(settings.SessionTTLSeconds) * time.Second)
	if accessExpiry.After(sessionExpiry) {
		accessExpiry = sessionExpiry
	}
	claims := tokenClaims{TokenType: "project_user", RegisteredClaims: jwt.RegisteredClaims{Subject: user, ID: session, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(accessExpiry)}}
	accessToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
	if err != nil {
		return deny(err)
	}
	if _, err = tx.ExecContext(ctx, "UPDATE auth_refresh_tokens SET used_at=now() WHERE token_hash=$1", tokenHash(token)); err != nil {
		return deny(err)
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO auth_refresh_tokens(token_hash,session_id,expires_at) VALUES($1,$2,$3)", tokenHash(next), session, expiry); err != nil {
		return deny(err)
	}
	if err = tx.Commit(); err != nil {
		return deny(err)
	}
	afterAuth(ctx, "refresh", user, "")
	return accessToken, accessExpiry, next, expiry, nil
}
func (s *Service) refreshHandler(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Token string `json:"refresh_token"`
	}
	if !httpx.ReadJSON(w, r, &request) {
		return
	}
	token, expiry, refresh, refreshExpiry, err := s.Refresh(r.Context(), request.Token)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, 200, map[string]any{"access_token": token, "expires_at": expiry, "refresh_token": refresh, "refresh_expires_at": refreshExpiry, "token_type": "bearer"})
}
func (s *Service) logoutAllHandler(w http.ResponseWriter, r *http.Request) {
	r = r.WithContext(withAuthEvents(r.Context()))
	user, err := s.Validate(r.Context(), BearerToken(r))
	if err != nil {
		writeAuthError(w, err)
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	defer tx.Rollback()
	if err = beforeAuth(r.Context(), tx, "signout_all", user.ID, user.Email); err != nil {
		writeAuthError(w, err)
		return
	}
	if _, err = tx.ExecContext(r.Context(), "UPDATE auth_sessions SET revoked_at=now() WHERE user_id=$1 AND revoked_at IS NULL", user.ID); err != nil {
		writeAuthError(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		writeAuthError(w, err)
		return
	}
	afterAuth(r.Context(), "signout_all", user.ID, user.Email)
	httpx.WriteJSON(w, 200, map[string]bool{"logged_out": true})
}
