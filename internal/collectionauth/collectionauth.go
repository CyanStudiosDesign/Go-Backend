// Package collectionauth provides end-user authentication scoped to a
// single table, including registration, JWT login/logout, and middleware.
package collectionauth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
)

var (
	ErrInvalidCredentials = errors.New("invalid identity or password")
	ErrUnauthorized       = errors.New("unauthorized")
)

type settings struct {
	secret []byte
	ttl    time.Duration
}

var runtimeSettings struct {
	sync.RWMutex
	settings
}

// Identity is the end-user row represented by a collection access token.
type Identity struct {
	TableName string `json:"table"`
	RowID     int    `json:"row_id"`
}

type tokenClaims struct {
	TableName string `json:"table"`
	RowID     int    `json:"row_id"`
	jwt.RegisteredClaims
}

// Configure sets the signing secret and token lifetime loaded by config.Load.
func Configure(secret string, ttl time.Duration) error {
	if secret == "" || ttl <= 0 {
		return fmt.Errorf("%w: JWT secret and positive TTL are required", db.ErrInvalid)
	}

	runtimeSettings.Lock()
	runtimeSettings.settings = settings{secret: []byte(secret), ttl: ttl}
	runtimeSettings.Unlock()
	return nil
}

func configuredSettings() (settings, error) {
	runtimeSettings.RLock()
	defer runtimeSettings.RUnlock()
	if len(runtimeSettings.secret) == 0 || runtimeSettings.ttl <= 0 {
		return settings{}, errors.New("collection auth is not configured")
	}
	return runtimeSettings.settings, nil
}

// EnableAuth marks a table as an auth collection and ensures password_hash
// exists and is non-nullable.
func EnableAuth(tableName, identityColumn string) error {
	identityExists, err := db.TableHasColumn(tableName, identityColumn)
	if err != nil {
		return err
	}
	if !identityExists {
		return fmt.Errorf("%w: identity column not found", db.ErrNotFound)
	}

	passwordExists, err := db.TableHasColumn(tableName, "password_hash")
	if err != nil {
		return err
	}
	if !passwordExists {
		if err := db.AddColumns(tableName, []db.Column{{Name: "password_hash", Type: "TEXT"}}); err != nil {
			return err
		}
	}

	if err := db.SetColumnNotNull(tableName, "password_hash"); err != nil {
		return err
	}
	return db.SetAuthCollection(tableName, identityColumn)
}

// Register hashes password and inserts a row into an enabled auth collection.
func Register(tableName string, fields map[string]any, password string) (int, error) {
	if password == "" {
		return 0, fmt.Errorf("%w: password is required", db.ErrInvalid)
	}

	identityColumn, err := db.GetAuthCollection(tableName)
	if err != nil {
		return 0, err
	}
	identity, ok := fields[identityColumn]
	if !ok || strings.TrimSpace(fmt.Sprint(identity)) == "" {
		return 0, fmt.Errorf("%w: %s is required", db.ErrInvalid, identityColumn)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return 0, err
	}

	values := make(map[string]any, len(fields)+1)
	for key, value := range fields {
		values[key] = value
	}
	values["password_hash"] = string(hash)
	return db.AddRow(tableName, values)
}

// Login verifies collection credentials and creates a revocable JWT session.
func Login(tableName, identity, password string) (string, time.Time, error) {
	identityColumn, err := db.GetAuthCollection(tableName)
	if err != nil {
		return "", time.Time{}, err
	}

	row, err := db.GetRowByColumn(tableName, identityColumn, identity)
	if errors.Is(err, db.ErrNotFound) {
		return "", time.Time{}, ErrInvalidCredentials
	}
	if err != nil {
		return "", time.Time{}, err
	}

	hash, ok := row["password_hash"].(string)
	if !ok || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return "", time.Time{}, ErrInvalidCredentials
	}
	rowID, ok := integerValue(row["id"])
	if !ok || rowID < 1 {
		return "", time.Time{}, errors.New("auth collection row has invalid id")
	}

	cfg, err := configuredSettings()
	if err != nil {
		return "", time.Time{}, err
	}
	jti, err := randomID()
	if err != nil {
		return "", time.Time{}, err
	}
	expiresAt := time.Now().Add(cfg.ttl)
	claims := tokenClaims{
		TableName: tableName,
		RowID:     rowID,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        jti,
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(cfg.secret)
	if err != nil {
		return "", time.Time{}, err
	}
	if err := db.CreateCollectionSession(jti, tableName, rowID, expiresAt); err != nil {
		return "", time.Time{}, err
	}
	return token, expiresAt, nil
}

// Logout revokes a correctly signed token even after its natural expiry.
func Logout(token string) error {
	claims, err := parseToken(token, true)
	if err != nil {
		return ErrUnauthorized
	}
	return db.DeleteCollectionSession(claims.ID)
}

// Validate verifies a token and confirms its live server-side session.
func Validate(token string) (*Identity, error) {
	claims, err := parseToken(token, false)
	if err != nil {
		return nil, ErrUnauthorized
	}

	tableName, rowID, expiresAt, err := db.GetCollectionSession(claims.ID)
	if errors.Is(err, db.ErrNotFound) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	if !expiresAt.After(time.Now()) {
		_ = db.DeleteCollectionSession(claims.ID)
		return nil, ErrUnauthorized
	}
	if tableName != claims.TableName || rowID != claims.RowID {
		return nil, ErrUnauthorized
	}
	return &Identity{TableName: tableName, RowID: rowID}, nil
}

func parseToken(token string, ignoreExpiry bool) (*tokenClaims, error) {
	if token == "" {
		return nil, ErrUnauthorized
	}
	cfg, err := configuredSettings()
	if err != nil {
		return nil, err
	}
	claims := new(tokenClaims)
	options := []jwt.ParserOption{jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()})}
	if ignoreExpiry {
		options = append(options, jwt.WithoutClaimsValidation())
	}
	parsed, err := jwt.ParseWithClaims(token, claims, func(parsed *jwt.Token) (any, error) {
		return cfg.secret, nil
	}, options...)
	if err != nil || !parsed.Valid || claims.ID == "" || claims.TableName == "" || claims.RowID < 1 {
		return nil, ErrUnauthorized
	}
	return claims, nil
}

func randomID() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func integerValue(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, true
	case int32:
		return int(number), true
	case int64:
		return int(number), true
	case float64:
		return int(number), number == float64(int(number))
	default:
		return 0, false
	}
}

type contextKey int

const identityContextKey contextKey = 0

// IdentityFromContext returns the collection identity attached by middleware.
func IdentityFromContext(ctx context.Context) (*Identity, bool) {
	identity, ok := ctx.Value(identityContextKey).(*Identity)
	return identity, ok
}

// WithIdentity returns a context containing an authenticated identity.
func WithIdentity(ctx context.Context, identity *Identity) context.Context {
	return context.WithValue(ctx, identityContextKey, identity)
}

// BearerToken extracts an Authorization bearer token.
func BearerToken(r *http.Request) string {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	parts := strings.Fields(header)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return parts[1]
}

// RequireCollectionAuth validates a bearer token for one auth collection.
func RequireCollectionAuth(tableName string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			identity, err := Validate(BearerToken(r))
			if err != nil || identity.TableName != tableName {
				httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
				return
			}
			next.ServeHTTP(w, r.WithContext(WithIdentity(r.Context(), identity)))
		})
	}
}
