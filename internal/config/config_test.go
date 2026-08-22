// Package config tests persisted generated secrets.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestGeneratedCredentialsPersistTogether(t *testing.T) {
	dataDir := t.TempDir()
	password, err := resolvePassword(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	jwtSecret, err := resolveJWTSecret(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if password == "" || jwtSecret == "" || password == jwtSecret {
		t.Fatal("expected distinct generated credentials")
	}

	data, err := os.ReadFile(filepath.Join(dataDir, "runtime", "credentials.json"))
	if err != nil {
		t.Fatal(err)
	}
	var stored credentials
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Password != password || stored.JWTSecret != jwtSecret {
		t.Fatalf("stored credentials do not match generated values: %#v", stored)
	}

	again, err := resolveJWTSecret(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if again != jwtSecret {
		t.Fatal("JWT secret did not persist across loads")
	}
}
