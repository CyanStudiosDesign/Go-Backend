// Package auth provides admin authentication: password hashing, opaque
// DB-backed session tokens, HTTP handlers for login/logout/me, and
// middleware that guards the rest of the API.
package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
)

var (
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrUnauthorized       = errors.New("unauthorized")
)

const (
	CookieName = "session"
	sessionTTL = 7 * 24 * time.Hour
)

type Service struct {
	db *sql.DB
}

func New(db *sql.DB) *Service {
	return &Service{db: db}
}

type Admin struct {
	ID    int    `json:"id"`
	Email string `json:"email"`
}

func (s *Service) HasAdmin(ctx context.Context) (bool, error) {
	var exists bool

	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM admin_users)").Scan(&exists)

	return exists, err
}

func (s *Service) CreateAdmin(ctx context.Context, email, password string) error {
	email, err := NormalizeAdminEmail(email)
	if err != nil {
		return err
	}
	hash, err := hashAdminPassword(password)
	if err != nil {
		return err
	}

	_, err = s.db.ExecContext(
		ctx,
		"INSERT INTO admin_users (email, password_hash) VALUES ($1, $2)",
		email,
		string(hash),
	)

	return explainAdminWrite(err)
}

// Login verifies credentials and creates a new session, returning the
// opaque token and its expiry.
func (s *Service) Login(ctx context.Context, email, password string) (string, time.Time, error) {
	var id int
	var hash string

	err := s.db.QueryRowContext(
		ctx,
		"SELECT id, password_hash FROM admin_users WHERE email = $1",
		strings.ToLower(email),
	).Scan(&id, &hash)

	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, ErrInvalidCredentials
	}
	if err != nil {
		return "", time.Time{}, err
	}

	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return "", time.Time{}, ErrInvalidCredentials
	}

	token, err := randomToken()
	if err != nil {
		return "", time.Time{}, err
	}

	expiresAt := time.Now().Add(sessionTTL)

	_, err = s.db.ExecContext(
		ctx,
		"INSERT INTO sessions (token, admin_id, expires_at) VALUES ($1, $2, $3)",
		token, id, expiresAt,
	)
	if err != nil {
		return "", time.Time{}, err
	}

	return token, expiresAt, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token = $1", token)
	return err
}

// Validate looks up the session and returns the admin it belongs to,
// clearing it if expired.
func (s *Service) Validate(ctx context.Context, token string) (*Admin, error) {
	if token == "" {
		return nil, ErrUnauthorized
	}

	var admin Admin
	var expiresAt time.Time

	err := s.db.QueryRowContext(ctx, `
		SELECT admin_users.id, admin_users.email, sessions.expires_at
		FROM sessions
		JOIN admin_users ON admin_users.id = sessions.admin_id
		WHERE sessions.token = $1
	`, token).Scan(&admin.ID, &admin.Email, &expiresAt)

	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}

	if time.Now().After(expiresAt) {
		_, _ = s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token = $1", token)
		return nil, ErrUnauthorized
	}

	return &admin, nil
}

func randomToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}

	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// --- HTTP ---

type credentialsRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (s *Service) LoginHandler(w http.ResponseWriter, r *http.Request) {
	var request credentialsRequest

	if !httpx.ReadJSON(w, r, &request) {
		return
	}

	if request.Email == "" || request.Password == "" {
		httpx.WriteError(w, http.StatusBadRequest, "email and password are required")
		return
	}

	token, expiresAt, err := s.Login(r.Context(), request.Email, request.Password)
	if err != nil {
		if errors.Is(err, ErrInvalidCredentials) {
			httpx.WriteError(w, http.StatusUnauthorized, "invalid email or password")
			return
		}

		httpx.WriteError(w, http.StatusInternalServerError, "unexpected server error")
		return
	}

	setSessionCookie(w, token, expiresAt)
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"message": "logged in"})
}

func (s *Service) LogoutHandler(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(CookieName); err == nil {
		_ = s.Logout(r.Context(), cookie.Value)
	}

	clearSessionCookie(w)
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"message": "logged out"})
}

func (s *Service) MeHandler(w http.ResponseWriter, r *http.Request) {
	admin, ok := adminFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "not authenticated")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, admin)
}

type contextKey int

const adminContextKey contextKey = 0

func adminFromContext(ctx context.Context) (*Admin, bool) {
	admin, ok := ctx.Value(adminContextKey).(*Admin)
	return admin, ok
}

// RequireAuth guards next, rejecting requests without a valid session
// cookie with 401. The authenticated admin is attached to the request
// context for downstream handlers (e.g. MeHandler).
func (s *Service) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(CookieName)
		if err != nil {
			httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
			return
		}

		admin, err := s.Validate(r.Context(), cookie.Value)
		if err != nil {
			httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
			return
		}

		ctx := context.WithValue(r.Context(), adminContextKey, admin)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func setSessionCookie(w http.ResponseWriter, token string, expiresAt time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		Expires:  expiresAt,
		HttpOnly: true,
		Secure:   os.Getenv("GB_COOKIE_SECURE") == "true",
		SameSite: http.SameSiteLaxMode,
	})
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   os.Getenv("GB_COOKIE_SECURE") == "true",
		SameSite: http.SameSiteLaxMode,
	})
}

// Routes registers /auth/login and /auth/logout (public) and /auth/me
// (requires a valid session) on mux.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /auth/login", s.LoginHandler)
	mux.HandleFunc("POST /auth/logout", s.LogoutHandler)
	mux.Handle("GET /auth/me", s.RequireAuth(http.HandlerFunc(s.MeHandler)))
}
