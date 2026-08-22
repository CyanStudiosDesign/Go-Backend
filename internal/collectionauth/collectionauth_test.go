// Package collectionauth tests token parsing and request authentication helpers.
package collectionauth

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestParseExpiredTokenForLogout(t *testing.T) {
	const secret = "test-secret-with-sufficient-entropy"
	if err := Configure(secret, time.Hour); err != nil {
		t.Fatal(err)
	}
	claims := tokenClaims{
		TableName: "customers",
		RowID:     7,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        "session-id",
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Hour)),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseToken(token, false); err == nil {
		t.Fatal("normal validation accepted an expired token")
	}
	parsed, err := parseToken(token, true)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.TableName != "customers" || parsed.RowID != 7 || parsed.ID != "session-id" {
		t.Fatalf("unexpected claims: %#v", parsed)
	}
}

func TestBearerToken(t *testing.T) {
	request := httptest.NewRequest("GET", "/", nil)
	request.Header.Set("Authorization", "bEaReR token-value")
	if got := BearerToken(request); got != "token-value" {
		t.Fatalf("BearerToken() = %q", got)
	}
}
