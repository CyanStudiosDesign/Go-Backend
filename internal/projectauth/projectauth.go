// Package projectauth implements project-wide end-user authentication.
// It is intentionally separate from dashboard administrator authentication
// and from ordinary application collections.
package projectauth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/lib/pq"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidCredentials   = errors.New("invalid email or password")
	ErrUnauthorized         = errors.New("unauthorized")
	ErrAuthDisabled         = errors.New("project authentication is disabled")
	ErrRegistrationDisabled = errors.New("user registration is disabled")
	ErrLoginDisabled        = errors.New("user login is disabled")
	ErrUserDisabled         = errors.New("user account is disabled")
	ErrNotFound             = errors.New("not found")
	ErrInvalid              = errors.New("invalid input")
)

const (
	StatusActive   = "active"
	StatusDisabled = "disabled"
	minPasswordLen = 8
	maxPasswordLen = 72
	minSessionTTL  = 5 * time.Minute
	maxSessionTTL  = 30 * 24 * time.Hour
)

type Service struct {
	db         *sql.DB
	secret     []byte
	defaultTTL time.Duration
	refreshTTL time.Duration
	mailer     Mailer
	publicURL  string
	emailOnce  sync.Once
	emailQueue chan emailJob
}

func New(db *sql.DB, secret string, defaultTTL time.Duration) (*Service, error) {
	if db == nil || secret == "" || defaultTTL <= 0 {
		return nil, fmt.Errorf("%w: database, JWT secret, and positive TTL are required", ErrInvalid)
	}
	return &Service{db: db, secret: []byte(secret), defaultTTL: defaultTTL}, nil
}

type Settings struct {
	PasswordPolicy           PasswordPolicy `json:"password_policy"`
	RedirectURLs             []string       `json:"redirect_urls"`
	AllowPasswordless        bool           `json:"allow_passwordless"`
	RequireEmailVerification bool           `json:"require_email_verification"`
	Enabled                  bool           `json:"enabled"`
	AllowRegistration        bool           `json:"allow_registration"`
	AllowLogin               bool           `json:"allow_login"`
	SessionTTLSeconds        int            `json:"session_ttl_seconds"`
	UpdatedAt                time.Time      `json:"updated_at"`
}

type User struct {
	EmailVerified bool           `json:"email_verified"`
	ID            string         `json:"id"`
	Email         string         `json:"email"`
	Status        string         `json:"status"`
	Metadata      map[string]any `json:"metadata"`
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
	LastSignInAt  *time.Time     `json:"last_sign_in_at,omitempty"`
}

type Session struct {
	ID        string     `json:"id"`
	UserID    string     `json:"user_id"`
	UserEmail string     `json:"user_email,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}

type Overview struct {
	Settings       Settings `json:"settings"`
	TotalUsers     int      `json:"total_users"`
	ActiveUsers    int      `json:"active_users"`
	DisabledUsers  int      `json:"disabled_users"`
	ActiveSessions int      `json:"active_sessions"`
	RecentUsers    []User   `json:"recent_users"`
}

type tokenClaims struct {
	TokenType string `json:"type"`
	jwt.RegisteredClaims
}

func (s *Service) GetSettings(ctx context.Context) (Settings, error) {
	var value Settings
	err := s.db.QueryRowContext(ctx, `
		SELECT enabled, allow_registration, allow_login, session_ttl_seconds, updated_at, require_email_verification,password_policy,redirect_urls,allow_passwordless
		FROM auth_settings WHERE id = 1
	`).Scan(&value.Enabled, &value.AllowRegistration, &value.AllowLogin,
		&value.SessionTTLSeconds, &value.UpdatedAt, &value.RequireEmailVerification, &value.PasswordPolicy, pq.Array(&value.RedirectURLs), &value.AllowPasswordless)
	return value, err
}

func (s *Service) UpdateSettings(ctx context.Context, value Settings) (Settings, error) {
	if value.RedirectURLs == nil {
		value.RedirectURLs = []string{}
	}
	value.PasswordPolicy.defaults()
	if !value.PasswordPolicy.valid() || len(value.RedirectURLs) > 50 {
		return Settings{}, ErrInvalid
	}
	for _, u := range value.RedirectURLs {
		if !validRedirect(u) {
			return Settings{}, fmt.Errorf("%w: redirect URLs must be exact HTTPS destinations (localhost HTTP is allowed)", ErrInvalid)
		}
	}
	if value.AllowPasswordless && (s.mailer == nil || len(value.RedirectURLs) == 0) {
		return Settings{}, fmt.Errorf("%w: passwordless requires SMTP and an approved application callback", ErrInvalid)
	}
	ttl := time.Duration(value.SessionTTLSeconds) * time.Second
	if ttl < minSessionTTL || ttl > maxSessionTTL {
		return Settings{}, fmt.Errorf("%w: session TTL must be between 300 and 2592000 seconds", ErrInvalid)
	}
	if value.RequireEmailVerification && s.mailer == nil {
		return Settings{}, fmt.Errorf("%w: configure SMTP and GB_PUBLIC_URL before requiring email verification", ErrInvalid)
	}

	err := s.db.QueryRowContext(ctx, `
		UPDATE auth_settings
		SET enabled = $1, allow_registration = $2, allow_login = $3,
			session_ttl_seconds = $4, updated_at = now(), require_email_verification=$5,password_policy=$6,redirect_urls=$7,allow_passwordless=$8
		WHERE id = 1
		RETURNING enabled, allow_registration, allow_login, session_ttl_seconds, updated_at, require_email_verification,password_policy,redirect_urls,allow_passwordless
	`, value.Enabled, value.AllowRegistration, value.AllowLogin, value.SessionTTLSeconds, value.RequireEmailVerification, value.PasswordPolicy, pq.Array(value.RedirectURLs), value.AllowPasswordless).
		Scan(&value.Enabled, &value.AllowRegistration, &value.AllowLogin,
			&value.SessionTTLSeconds, &value.UpdatedAt, &value.RequireEmailVerification, &value.PasswordPolicy, pq.Array(&value.RedirectURLs), &value.AllowPasswordless)
	return value, err
}

func normalizeEmail(value string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(value))
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || len(email) > 320 {
		return "", fmt.Errorf("%w: a valid email is required", ErrInvalid)
	}
	return email, nil
}

func validatePassword(password string) error {
	if len(password) < minPasswordLen || len(password) > maxPasswordLen {
		return fmt.Errorf("%w: password must be between %d and %d bytes", ErrInvalid, minPasswordLen, maxPasswordLen)
	}
	return nil
}

func (s *Service) Register(ctx context.Context, email, password string, metadata map[string]any) (*User, error) {
	ctx = withAuthEvents(ctx)
	settings, err := s.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	if !settings.Enabled {
		return nil, ErrAuthDisabled
	}
	if !settings.AllowRegistration {
		return nil, ErrRegistrationDisabled
	}
	email, err = normalizeEmail(email)
	if err != nil {
		return nil, err
	}
	if err := settings.PasswordPolicy.Check(password); err != nil {
		return nil, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	id, err := randomUUID()
	if err != nil {
		return nil, err
	}
	if metadata == nil {
		metadata = map[string]any{}
	}
	encodedMetadata, err := json.Marshal(metadata)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid metadata", ErrInvalid)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = beforeAuth(ctx, tx, "signup", id, email); err != nil {
		return nil, err
	}
	var user User
	var rawMetadata []byte
	err = tx.QueryRowContext(ctx, `
		INSERT INTO auth_users (id, email, password_hash, metadata)
		VALUES ($1, $2, $3, $4)
		RETURNING id, email, status, metadata, created_at, updated_at, last_sign_in_at, email_verified
	`, id, email, string(hash), encodedMetadata).
		Scan(&user.ID, &user.Email, &user.Status, &rawMetadata,
			&user.CreatedAt, &user.UpdatedAt, &user.LastSignInAt, &user.EmailVerified)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(rawMetadata, &user.Metadata); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	afterAuth(ctx, "signup", user.ID, user.Email)
	if settings.RequireEmailVerification {
		s.enqueueEmail(user.Email, "verify")
	}
	return &user, nil
}

func (s *Service) Login(ctx context.Context, email, password string) (string, time.Time, *User, error) {
	settings, err := s.GetSettings(ctx)
	if err != nil {
		return "", time.Time{}, nil, err
	}
	if !settings.Enabled {
		return "", time.Time{}, nil, ErrAuthDisabled
	}
	if !settings.AllowLogin {
		return "", time.Time{}, nil, ErrLoginDisabled
	}
	email, err = normalizeEmail(email)
	if err != nil {
		return "", time.Time{}, nil, ErrInvalidCredentials
	}
	var user User
	var hash string
	var rawMetadata []byte
	err = s.db.QueryRowContext(ctx, `
		SELECT id, email, password_hash, status, metadata, created_at, updated_at, last_sign_in_at, email_verified
		FROM auth_users WHERE email = $1
	`, email).Scan(&user.ID, &user.Email, &hash, &user.Status, &rawMetadata,
		&user.CreatedAt, &user.UpdatedAt, &user.LastSignInAt, &user.EmailVerified)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, nil, ErrInvalidCredentials
	}
	if err != nil {
		return "", time.Time{}, nil, err
	}
	if user.Status != StatusActive {
		return "", time.Time{}, nil, ErrUserDisabled
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return "", time.Time{}, nil, ErrInvalidCredentials
	}
	if settings.RequireEmailVerification && !user.EmailVerified {
		return "", time.Time{}, nil, ErrEmailUnverified
	}
	_ = json.Unmarshal(rawMetadata, &user.Metadata)

	return s.newSession(ctx, user, settings)
}

func (s *Service) newSession(ctx context.Context, user User, settings Settings) (string, time.Time, *User, error) {
	ctx = withAuthEvents(ctx)
	sessionID, err := randomToken(24)
	if err != nil {
		return "", time.Time{}, nil, err
	}
	ttl := time.Duration(settings.SessionTTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = s.defaultTTL
	}
	expiresAt := time.Now().Add(ttl)
	now := time.Now()
	claims := tokenClaims{
		TokenType: "project_user",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   user.ID,
			ID:        sessionID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
	if err != nil {
		return "", time.Time{}, nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", time.Time{}, nil, err
	}
	defer tx.Rollback()
	var active bool
	if err = tx.QueryRowContext(ctx, "SELECT status='active' FROM auth_users WHERE id=$1 FOR UPDATE", user.ID).Scan(&active); err != nil || !active {
		return "", time.Time{}, nil, ErrUnauthorized
	}
	if err = beforeAuth(ctx, tx, "signin", user.ID, user.Email); err != nil {
		return "", time.Time{}, nil, err
	}
	if _, err := tx.ExecContext(ctx, `
        INSERT INTO auth_sessions (id, user_id, expires_at) VALUES ($1, $2, $3)
	`, sessionID, user.ID, expiresAt); err != nil {
		return "", time.Time{}, nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE auth_users SET last_sign_in_at = $1, updated_at = now() WHERE id = $2
	`, now, user.ID); err != nil {
		return "", time.Time{}, nil, err
	}
	if err := tx.Commit(); err != nil {
		return "", time.Time{}, nil, err
	}
	afterAuth(ctx, "signin", user.ID, user.Email)
	user.LastSignInAt = &now
	return token, expiresAt, &user, nil
}

func (s *Service) parseToken(token string, ignoreExpiry bool) (*tokenClaims, error) {
	if token == "" {
		return nil, ErrUnauthorized
	}
	claims := new(tokenClaims)
	options := []jwt.ParserOption{jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()})}
	if ignoreExpiry {
		options = append(options, jwt.WithoutClaimsValidation())
	}
	parsed, err := jwt.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) {
		return s.secret, nil
	}, options...)
	if err != nil || !parsed.Valid || claims.TokenType != "project_user" ||
		claims.Subject == "" || claims.ID == "" {
		return nil, ErrUnauthorized
	}
	return claims, nil
}

func (s *Service) Validate(ctx context.Context, token string) (*User, error) {
	settings, err := s.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	if !settings.Enabled {
		return nil, ErrUnauthorized
	}
	claims, err := s.parseToken(token, false)
	if err != nil {
		return nil, ErrUnauthorized
	}
	var user User
	var rawMetadata []byte
	var expiresAt time.Time
	var revokedAt sql.NullTime
	err = s.db.QueryRowContext(ctx, `
		SELECT u.id, u.email, u.status, u.metadata, u.created_at, u.updated_at,
			u.last_sign_in_at, u.email_verified, s.expires_at, s.revoked_at
		FROM auth_sessions s
		JOIN auth_users u ON u.id = s.user_id
		WHERE s.id = $1 AND s.user_id = $2
	`, claims.ID, claims.Subject).Scan(&user.ID, &user.Email, &user.Status, &rawMetadata,
		&user.CreatedAt, &user.UpdatedAt, &user.LastSignInAt, &user.EmailVerified, &expiresAt, &revokedAt)
	if err := sessionValidationError(err, revokedAt, expiresAt); err != nil {
		return nil, err
	}
	if user.Status != StatusActive {
		return nil, ErrUserDisabled
	}
	if settings.RequireEmailVerification && !user.EmailVerified {
		return nil, ErrEmailUnverified
	}
	if err := json.Unmarshal(rawMetadata, &user.Metadata); err != nil {
		return nil, err
	}
	return &user, nil
}

func sessionValidationError(queryErr error, revokedAt sql.NullTime, expiresAt time.Time) error {
	if errors.Is(queryErr, sql.ErrNoRows) {
		return ErrUnauthorized
	}
	if queryErr != nil {
		return queryErr
	}
	if revokedAt.Valid || !expiresAt.After(time.Now()) {
		return ErrUnauthorized
	}
	return nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	ctx = withAuthEvents(ctx)
	claims, err := s.parseToken(token, true)
	if err != nil {
		return ErrUnauthorized
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = beforeAuth(ctx, tx, "signout", claims.Subject, ""); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx,
		"UPDATE auth_sessions SET revoked_at = now() WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL",
		claims.ID, claims.Subject)
	if err != nil {
		return err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return ErrUnauthorized
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	afterAuth(ctx, "signout", claims.Subject, "")
	return nil
}

func (s *Service) ChangePassword(ctx context.Context, token, currentPassword, newPassword string) error {
	ctx = withAuthEvents(ctx)
	user, err := s.Validate(ctx, token)
	if err != nil {
		return err
	}
	if err := s.checkPassword(ctx, newPassword); err != nil {
		return err
	}
	var hash string
	if err := s.db.QueryRowContext(ctx, "SELECT password_hash FROM auth_users WHERE id = $1", user.ID).Scan(&hash); err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(currentPassword)) != nil {
		return ErrInvalidCredentials
	}
	newHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	claims, err := s.parseToken(token, false)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = beforeAuth(ctx, tx, "password_change", user.ID, user.Email); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		"UPDATE auth_users SET password_hash = $1, updated_at = now() WHERE id = $2",
		string(newHash), user.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE auth_sessions SET revoked_at = now()
		WHERE user_id = $1 AND id <> $2 AND revoked_at IS NULL
	`, user.ID, claims.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM auth_action_tokens WHERE user_id=$1 AND purpose IN ('reset','magic')", user.ID); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	afterAuth(ctx, "password_change", user.ID, user.Email)
	return nil
}

func (s *Service) ListOwnSessions(ctx context.Context, token string) ([]Session, error) {
	user, err := s.Validate(ctx, token)
	if err != nil {
		return nil, err
	}
	return s.listSessions(ctx, user.ID, false)
}

func (s *Service) RevokeOwnSession(ctx context.Context, token, sessionID string) error {
	user, err := s.Validate(ctx, token)
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE auth_sessions SET revoked_at = now()
		WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL
	`, sessionID, user.ID)
	if err != nil {
		return err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) ListUsers(ctx context.Context, query, status string) ([]User, error) {
	if status != "" && status != StatusActive && status != StatusDisabled {
		return nil, fmt.Errorf("%w: invalid status", ErrInvalid)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, email, status, metadata, created_at, updated_at, last_sign_in_at, email_verified
		FROM auth_users
		WHERE ($1 = '' OR email ILIKE '%' || $1 || '%')
		AND ($2 = '' OR status = $2)
		ORDER BY created_at DESC
		LIMIT 200
	`, strings.TrimSpace(query), status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanUsers(rows)
}

func (s *Service) GetUser(ctx context.Context, id string) (*User, error) {
	var user User
	var rawMetadata []byte
	err := s.db.QueryRowContext(ctx, `
		SELECT id, email, status, metadata, created_at, updated_at, last_sign_in_at, email_verified
		FROM auth_users WHERE id = $1
	`, id).Scan(&user.ID, &user.Email, &user.Status, &rawMetadata,
		&user.CreatedAt, &user.UpdatedAt, &user.LastSignInAt, &user.EmailVerified)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(rawMetadata, &user.Metadata); err != nil {
		return nil, err
	}
	return &user, nil
}

func (s *Service) SetUserStatus(ctx context.Context, id, status string) (*User, error) {
	ctx = withAuthEvents(ctx)
	if status != StatusActive && status != StatusDisabled {
		return nil, fmt.Errorf("%w: invalid status", ErrInvalid)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	operation := "user_enabled"
	if status == StatusDisabled {
		operation = "user_disabled"
	}
	if err = beforeAuth(ctx, tx, operation, id, ""); err != nil {
		return nil, err
	}
	result, err := tx.ExecContext(ctx,
		"UPDATE auth_users SET status = $1, updated_at = now() WHERE id = $2", status, id)
	if err != nil {
		return nil, err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return nil, ErrNotFound
	}
	if status == StatusDisabled {
		if _, err := tx.ExecContext(ctx,
			"UPDATE auth_sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL", id); err != nil {
			return nil, err
		}
	}
	if status == StatusDisabled {
		if _, err := tx.ExecContext(ctx, "DELETE FROM auth_action_tokens WHERE user_id=$1", id); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	afterAuth(ctx, operation, id, "")
	return s.GetUser(ctx, id)
}

func (s *Service) DeleteUser(ctx context.Context, id string) error {
	ctx = withAuthEvents(ctx)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var email string
	if err = tx.QueryRowContext(ctx, "SELECT email FROM auth_users WHERE id=$1 FOR UPDATE", id).Scan(&email); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if err = beforeAuth(ctx, tx, "user_deleted", id, email); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "DELETE FROM auth_users WHERE id = $1", id)
	if err != nil {
		return err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return ErrNotFound
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	afterAuth(ctx, "user_deleted", id, email)
	return nil
}

func (s *Service) Overview(ctx context.Context) (Overview, error) {
	settings, err := s.GetSettings(ctx)
	if err != nil {
		return Overview{}, err
	}
	value := Overview{Settings: settings, RecentUsers: []User{}}
	err = s.db.QueryRowContext(ctx, `
		SELECT count(*), count(*) FILTER (WHERE status = 'active'),
			count(*) FILTER (WHERE status = 'disabled') FROM auth_users
	`).Scan(&value.TotalUsers, &value.ActiveUsers, &value.DisabledUsers)
	if err != nil {
		return Overview{}, err
	}
	if err := s.db.QueryRowContext(ctx, `
		SELECT count(*) FROM auth_sessions
		WHERE revoked_at IS NULL AND expires_at > now()
	`).Scan(&value.ActiveSessions); err != nil {
		return Overview{}, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, email, status, metadata, created_at, updated_at, last_sign_in_at, email_verified
		FROM auth_users ORDER BY created_at DESC LIMIT 5
	`)
	if err != nil {
		return Overview{}, err
	}
	defer rows.Close()
	value.RecentUsers, err = scanUsers(rows)
	return value, err
}

func (s *Service) ListSessions(ctx context.Context) ([]Session, error) {
	return s.listSessions(ctx, "", true)
}

func (s *Service) listSessions(ctx context.Context, userID string, includeEmail bool) ([]Session, error) {
	query := `
		SELECT s.id, s.user_id, u.email, s.created_at, s.expires_at, s.revoked_at
		FROM auth_sessions s JOIN auth_users u ON u.id = s.user_id
		ORDER BY s.created_at DESC LIMIT 200
	`
	var rows *sql.Rows
	var err error
	if userID == "" {
		rows, err = s.db.QueryContext(ctx, query)
	} else {
		query = `
			SELECT s.id, s.user_id, u.email, s.created_at, s.expires_at, s.revoked_at
			FROM auth_sessions s JOIN auth_users u ON u.id = s.user_id
			WHERE s.user_id = $1
			ORDER BY s.created_at DESC LIMIT 200
		`
		rows, err = s.db.QueryContext(ctx, query, userID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Session, 0)
	for rows.Next() {
		var item Session
		if err := rows.Scan(&item.ID, &item.UserID, &item.UserEmail,
			&item.CreatedAt, &item.ExpiresAt, &item.RevokedAt); err != nil {
			return nil, err
		}
		if !includeEmail {
			item.UserEmail = ""
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

type userRows interface {
	Next() bool
	Scan(...any) error
	Err() error
}

func scanUsers(rows userRows) ([]User, error) {
	items := make([]User, 0)
	for rows.Next() {
		var item User
		var rawMetadata []byte
		if err := rows.Scan(&item.ID, &item.Email, &item.Status, &rawMetadata,
			&item.CreatedAt, &item.UpdatedAt, &item.LastSignInAt, &item.EmailVerified); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(rawMetadata, &item.Metadata); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func randomToken(size int) (string, error) {
	buffer := make([]byte, size)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buffer), nil
}

func randomUUID() (string, error) {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	buffer[6] = (buffer[6] & 0x0f) | 0x40
	buffer[8] = (buffer[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(buffer)
	return fmt.Sprintf("%s-%s-%s-%s-%s", encoded[0:8], encoded[8:12], encoded[12:16], encoded[16:20], encoded[20:32]), nil
}

func IsUniqueViolation(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && pqErr.Code == "23505"
}
