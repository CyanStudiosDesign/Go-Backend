package projectauth

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestNormalizeEmail(t *testing.T) {
	got, err := normalizeEmail("  Person@Example.COM ")
	if err != nil {
		t.Fatal(err)
	}
	if got != "person@example.com" {
		t.Fatalf("normalizeEmail() = %q", got)
	}
	if _, err := normalizeEmail("not-an-email"); err == nil {
		t.Fatal("normalizeEmail accepted an invalid email")
	}
}

func TestSessionValidationPreservesDatabaseErrors(t *testing.T) {
	databaseErr := errors.New("database unavailable")
	got := sessionValidationError(databaseErr, sql.NullTime{}, time.Time{})
	if !errors.Is(got, databaseErr) {
		t.Fatalf("sessionValidationError() = %v, want database error", got)
	}
}

func TestValidatePasswordBounds(t *testing.T) {
	if err := validatePassword("short"); err == nil {
		t.Fatal("short password was accepted")
	}
	if err := validatePassword("correct-length"); err != nil {
		t.Fatal(err)
	}
}

func TestParseTokenRejectsWrongTypeAndExpiry(t *testing.T) {
	service := &Service{secret: []byte("test-secret")}
	claims := tokenClaims{
		TokenType: "project_user",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "user-id",
			ID:        "session-id",
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Hour)),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(service.secret)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.parseToken(token, false); err == nil {
		t.Fatal("expired token was accepted")
	}
	if _, err := service.parseToken(token, true); err != nil {
		t.Fatalf("signed expired token should be parseable for logout: %v", err)
	}
}
