// Package config resolves runtime configuration for both cmd/server and cmd/setup
// from flags and environment variables, with absolute (never cwd-relative) paths.
package config

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

type Mode string

const (
	ModeEmbedded Mode = "embedded"
	ModeExternal Mode = "external"
)

type EmbeddedConfig struct {
	Port        int    // Postgres listen port
	DataPath    string // PGDATA directory
	RuntimePath string // cached downloaded Postgres binaries
	Database    string
	Username    string
	Password    string
}

type Config struct {
	Mode Mode

	HTTPPort       int
	AllowedOrigins []string

	Embedded    EmbeddedConfig
	ExternalDSN string
}

// credentials is persisted alongside the embedded cluster so a randomly
// generated password survives across process restarts.
type credentials struct {
	Password string `json:"password"`
}

// Load parses configuration from flags and environment variables. Callers
// that need their own additional flags (e.g. cmd/setup's --seed) should
// construct a *flag.FlagSet, register those flags on it, and pass it in —
// Load adds its own flags to the same set before parsing, so both sets of
// flags end up populated together. Pass nil to use a fresh FlagSet.
func Load(fs *flag.FlagSet) (*Config, error) {
	if fs == nil {
		fs = flag.NewFlagSet(os.Args[0], flag.ExitOnError)
	}

	mode := fs.String("mode", envOrDefault("GB_MODE", string(ModeEmbedded)), "database mode: embedded or external")
	dataDir := fs.String("data-dir", envOrDefault("GB_DATA_DIR", defaultDataDir()), "base directory for the embedded Postgres cluster (contains data/ and runtime/)")
	pgPort := fs.String("pg-port", envOrDefault("GB_PG_PORT", "5433"), "port for the embedded Postgres instance")
	pgDatabase := fs.String("pg-database", envOrDefault("GB_PG_DATABASE", "app"), "database name for the embedded Postgres instance")
	pgUsername := fs.String("pg-user", envOrDefault("GB_PG_USER", "postgres"), "username for the embedded Postgres instance")
	pgPassword := fs.String("pg-password", os.Getenv("GB_PG_PASSWORD"), "password for the embedded Postgres instance (auto-generated and persisted if omitted)")
	externalDSN := fs.String("external-dsn", os.Getenv("GB_EXTERNAL_DSN"), "Postgres connection string to use when --mode=external")
	httpPort := fs.String("port", envOrDefault("GB_PORT", "8080"), "HTTP port for the API server")
	allowedOrigins := fs.String("allowed-origins", envOrDefault("GB_ALLOWED_ORIGINS", "http://localhost:5173,http://127.0.0.1:5173"), "comma-separated list of origins allowed by CORS")

	if err := fs.Parse(os.Args[1:]); err != nil {
		return nil, err
	}

	cfg := &Config{
		Mode:           Mode(*mode),
		ExternalDSN:    *externalDSN,
		AllowedOrigins: splitAndTrim(*allowedOrigins),
	}

	if cfg.Mode != ModeEmbedded && cfg.Mode != ModeExternal {
		return nil, fmt.Errorf("invalid --mode %q: must be %q or %q", *mode, ModeEmbedded, ModeExternal)
	}

	port, err := strconv.Atoi(*httpPort)
	if err != nil {
		return nil, fmt.Errorf("invalid --port %q: %w", *httpPort, err)
	}
	cfg.HTTPPort = port

	if cfg.Mode == ModeExternal {
		if cfg.ExternalDSN == "" {
			return nil, fmt.Errorf("--external-dsn (or GB_EXTERNAL_DSN) is required when --mode=external")
		}
		return cfg, nil
	}

	// Embedded mode from here on.
	absDataDir, err := filepath.Abs(*dataDir)
	if err != nil {
		return nil, fmt.Errorf("resolving data dir: %w", err)
	}

	pgPortNum, err := strconv.Atoi(*pgPort)
	if err != nil {
		return nil, fmt.Errorf("invalid --pg-port %q: %w", *pgPort, err)
	}

	password := *pgPassword
	if password == "" {
		password, err = resolvePassword(absDataDir)
		if err != nil {
			return nil, fmt.Errorf("resolving embedded Postgres password: %w", err)
		}
	}

	cfg.Embedded = EmbeddedConfig{
		Port:        pgPortNum,
		DataPath:    filepath.Join(absDataDir, "data"),
		RuntimePath: filepath.Join(absDataDir, "runtime"),
		Database:    *pgDatabase,
		Username:    *pgUsername,
		Password:    password,
	}

	return cfg, nil
}

// resolvePassword reuses a previously generated password if one exists
// (db/runtime/credentials.json, already gitignored alongside the rest of
// db/runtime/), otherwise generates and persists a random one. This keeps
// setup fully automatic without hardcoding a secret in source.
func resolvePassword(dataDir string) (string, error) {
	runtimeDir := filepath.Join(dataDir, "runtime")
	credsPath := filepath.Join(runtimeDir, "credentials.json")

	if data, err := os.ReadFile(credsPath); err == nil {
		var creds credentials
		if err := json.Unmarshal(data, &creds); err != nil {
			return "", fmt.Errorf("parsing %s: %w", credsPath, err)
		}

		if creds.Password != "" {
			return creds.Password, nil
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}

	if err := os.MkdirAll(runtimeDir, 0o700); err != nil {
		return "", err
	}

	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	password := base64.RawURLEncoding.EncodeToString(buf)

	encoded, err := json.Marshal(credentials{Password: password})
	if err != nil {
		return "", err
	}

	if err := os.WriteFile(credsPath, encoded, 0o600); err != nil {
		return "", err
	}

	return password, nil
}

// defaultDataDir anchors to this source file's location (baked in at build
// time) so the resolved path is absolute and independent of the process's
// current working directory or install location, per the plan's requirement
// to never default to a cwd-relative path.
func defaultDataDir() string {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		// Fall back to cwd only if the runtime genuinely can't tell us
		// where this binary was built from.
		return "db"
	}

	// this file: <repoRoot>/internal/config/config.go
	repoRoot := filepath.Dir(filepath.Dir(filepath.Dir(thisFile)))
	return filepath.Join(repoRoot, "db")
}

func envOrDefault(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

func splitAndTrim(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
