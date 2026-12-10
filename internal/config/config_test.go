// Package config tests persisted generated secrets.
package config

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

func TestCLIInstallationPaths(t *testing.T) {
	base := t.TempDir()
	args := os.Args
	t.Cleanup(func() { os.Args = args })
	os.Args = []string{"cyan-server", "--mode=embedded", "--host=127.0.0.1", "--port=18080",
		"--data-dir=" + filepath.Join(base, "data"),
		"--pg-data-path=" + filepath.Join(base, "data", "postgres"),
		"--pg-runtime-path=" + filepath.Join(base, "runtime", "postgres")}
	cfg, err := Load(flag.NewFlagSet("test", flag.ContinueOnError))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPHost != "127.0.0.1" || cfg.HTTPPort != 18080 {
		t.Fatal("unexpected HTTP address")
	}
	if cfg.Embedded.DataPath != filepath.Join(base, "data", "postgres") {
		t.Fatal("database must use persistent data directory")
	}
	if cfg.Embedded.RuntimePath != filepath.Join(base, "runtime", "postgres") {
		t.Fatal("Postgres binaries must use replaceable runtime directory")
	}
	if _, err := os.Stat(filepath.Join(base, "data", "runtime", "credentials.json")); err != nil {
		t.Fatal("credentials must live under persistent data:", err)
	}
}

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
