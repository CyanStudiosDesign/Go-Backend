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
	"time"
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
	ProjectDir   string
	Mode         Mode
	DataDir      string
	PoolMaxOpen  int
	PoolMaxIdle  int
	PoolLifetime time.Duration
	PoolIdleTime time.Duration
	RefreshTTL   time.Duration

	HTTPPort       int
	HTTPHost       string
	FilesDir       string
	AllowedOrigins []string
	JWTSecret      string
	JWTTTL         time.Duration
	APIRateLimit   int
	AuthRateLimit  int
	RateWindow     time.Duration

	Embedded    EmbeddedConfig
	ExternalDSN string
}

// credentials is persisted alongside the embedded cluster so a randomly
// generated password survives across process restarts.
type credentials struct {
	Password  string `json:"password,omitempty"`
	JWTSecret string `json:"jwt_secret,omitempty"`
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

	projectDir := fs.String("project-dir", envOrDefault("GB_PROJECT_DIR", "."), "project extension source/build directory")
	mode := fs.String("mode", envOrDefault("GB_MODE", string(ModeEmbedded)), "database mode: embedded or external")
	dataDir := fs.String("data-dir", envOrDefault("GB_DATA_DIR", defaultDataDir()), "base directory for the embedded Postgres cluster (contains data/ and runtime/)")
	pgDataPath := fs.String("pg-data-path", os.Getenv("GB_PG_DATA_PATH"), "optional Postgres data directory override")
	pgRuntimePath := fs.String("pg-runtime-path", os.Getenv("GB_PG_RUNTIME_PATH"), "optional replaceable Postgres runtime directory override")
	pgPort := fs.String("pg-port", envOrDefault("GB_PG_PORT", "5433"), "port for the embedded Postgres instance")
	pgDatabase := fs.String("pg-database", envOrDefault("GB_PG_DATABASE", "app"), "database name for the embedded Postgres instance")
	pgUsername := fs.String("pg-user", envOrDefault("GB_PG_USER", "postgres"), "username for the embedded Postgres instance")
	pgPassword := fs.String("pg-password", os.Getenv("GB_PG_PASSWORD"), "password for the embedded Postgres instance (auto-generated and persisted if omitted)")
	externalDSN := fs.String("external-dsn", os.Getenv("GB_EXTERNAL_DSN"), "Postgres connection string to use when --mode=external")
	httpPort := fs.String("port", envOrDefault("GB_PORT", "8080"), "HTTP port for the API server")
	httpHost := fs.String("host", envOrDefault("GB_HOST", "127.0.0.1"), "HTTP bind address; use 0.0.0.0 for remote access")
	allowedOrigins := fs.String("allowed-origins", envOrDefault("GB_ALLOWED_ORIGINS", "http://localhost:5173,http://127.0.0.1:5173"), "comma-separated list of origins allowed by CORS")
	jwtSecret := fs.String("jwt-secret", os.Getenv("GB_JWT_SECRET"), "secret used to sign collection access tokens (auto-generated and persisted if omitted)")
	jwtTTL := fs.String("jwt-ttl", envOrDefault("GB_JWT_TTL", "24h"), "lifetime of collection access tokens")

	apiLimit := fs.Int("api-rate-limit", envInt("GB_API_RATE_LIMIT", 300), "API requests per peer per window; 0 disables")
	authLimit := fs.Int("auth-rate-limit", envInt("GB_AUTH_RATE_LIMIT", 30), "Auth requests per peer per window; 0 disables")
	window := fs.Int("rate-window-seconds", envInt("GB_RATE_LIMIT_WINDOW_SECONDS", 60), "Rate limit window in seconds")
	maxOpen := fs.Int("db-max-open", envInt("GB_DB_MAX_OPEN", 20), "Maximum open database connections (minimum 2)")
	maxIdle := fs.Int("db-max-idle", envInt("GB_DB_MAX_IDLE", 5), "Maximum idle database connections")
	lifetime := fs.String("db-lifetime", envOrDefault("GB_DB_LIFETIME", "30m"), "Database connection lifetime")
	idleTime := fs.String("db-idle-time", envOrDefault("GB_DB_IDLE_TIME", "5m"), "Idle connection lifetime")
	refreshTTL := fs.String("refresh-ttl", envOrDefault("GB_REFRESH_TTL", "720h"), "Absolute refresh session lifetime")
	if err := fs.Parse(os.Args[1:]); err != nil {
		return nil, err
	}

	cfg := &Config{
		Mode:           Mode(*mode),
		HTTPHost:       *httpHost,
		ExternalDSN:    *externalDSN,
		AllowedOrigins: splitAndTrim(*allowedOrigins),
	}

	if cfg.Mode != ModeEmbedded && cfg.Mode != ModeExternal {
		return nil, fmt.Errorf("invalid --mode %q: must be %q or %q", *mode, ModeEmbedded, ModeExternal)
	}

	if *apiLimit < 0 || *authLimit < 0 || *window < 1 {
		return nil, fmt.Errorf("rate limits must be nonnegative and window positive")
	}
	cfg.APIRateLimit = *apiLimit
	cfg.AuthRateLimit = *authLimit
	cfg.RateWindow = time.Duration(*window) * time.Second
	port, err := strconv.Atoi(*httpPort)
	if err != nil || port < 1 || port > 65535 {
		return nil, fmt.Errorf("invalid --port %q: use 1–65535", *httpPort)
	}
	cfg.HTTPPort = port

	ttl, err := time.ParseDuration(*jwtTTL)
	if err != nil || ttl <= 0 {
		return nil, fmt.Errorf("invalid --jwt-ttl %q: must be a positive duration", *jwtTTL)
	}
	cfg.JWTTTL = ttl
	if *maxOpen < 2 || *maxIdle < 0 || *maxIdle > *maxOpen {
		return nil, fmt.Errorf("database pool requires max-open>=2 and 0<=max-idle<=max-open")
	}
	cfg.PoolMaxOpen = *maxOpen
	cfg.PoolMaxIdle = *maxIdle
	cfg.PoolLifetime, err = time.ParseDuration(*lifetime)
	if err != nil || cfg.PoolLifetime <= 0 {
		return nil, fmt.Errorf("invalid database lifetime")
	}
	cfg.PoolIdleTime, err = time.ParseDuration(*idleTime)
	if err != nil || cfg.PoolIdleTime <= 0 {
		return nil, fmt.Errorf("invalid database idle time")
	}
	cfg.RefreshTTL, err = time.ParseDuration(*refreshTTL)
	if err != nil || cfg.RefreshTTL < 5*time.Minute || cfg.RefreshTTL > 8760*time.Hour {
		return nil, fmt.Errorf("refresh TTL must be between 5 minutes and 365 days")
	}

	cfg.ProjectDir, err = filepath.Abs(*projectDir)
	if err != nil {
		return nil, err
	}
	absDataDir, err := filepath.Abs(*dataDir)
	if err != nil {
		return nil, fmt.Errorf("resolving data dir: %w", err)
	}
	cfg.DataDir = absDataDir
	cfg.FilesDir = filepath.Join(absDataDir, "uploads")

	cfg.JWTSecret = *jwtSecret
	if cfg.JWTSecret == "" {
		cfg.JWTSecret, err = resolveJWTSecret(absDataDir)
		if err != nil {
			return nil, fmt.Errorf("resolving JWT secret: %w", err)
		}
	}

	if cfg.Mode == ModeExternal {
		if cfg.ExternalDSN == "" {
			return nil, fmt.Errorf("--external-dsn (or GB_EXTERNAL_DSN) is required when --mode=external")
		}
		return cfg, nil
	}

	// Embedded mode from here on.
	pgPortNum, err := strconv.Atoi(*pgPort)
	if err != nil || pgPortNum < 1 || pgPortNum > 65535 {
		return nil, fmt.Errorf("invalid --pg-port %q: use 1–65535", *pgPort)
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
	if *pgDataPath != "" {
		cfg.Embedded.DataPath, err = filepath.Abs(*pgDataPath)
		if err != nil {
			return nil, fmt.Errorf("resolving Postgres data path: %w", err)
		}
	}
	if *pgRuntimePath != "" {
		cfg.Embedded.RuntimePath, err = filepath.Abs(*pgRuntimePath)
		if err != nil {
			return nil, fmt.Errorf("resolving Postgres runtime path: %w", err)
		}
	}

	return cfg, nil
}

// resolvePassword reuses a previously generated password if one exists
// (db/runtime/credentials.json, already gitignored alongside the rest of
// db/runtime/), otherwise generates and persists a random one. This keeps
// setup fully automatic without hardcoding a secret in source.
func resolvePassword(dataDir string) (string, error) {
	creds, err := readCredentials(dataDir)
	if err != nil {
		return "", err
	}
	if creds.Password != "" {
		return creds.Password, nil
	}

	creds.Password, err = randomSecret(24)
	if err != nil {
		return "", err
	}
	if err := writeCredentials(dataDir, creds); err != nil {
		return "", err
	}
	return creds.Password, nil
}

func resolveJWTSecret(dataDir string) (string, error) {
	creds, err := readCredentials(dataDir)
	if err != nil {
		return "", err
	}
	if creds.JWTSecret != "" {
		return creds.JWTSecret, nil
	}

	creds.JWTSecret, err = randomSecret(32)
	if err != nil {
		return "", err
	}
	if err := writeCredentials(dataDir, creds); err != nil {
		return "", err
	}
	return creds.JWTSecret, nil
}

func readCredentials(dataDir string) (credentials, error) {
	credsPath := filepath.Join(dataDir, "runtime", "credentials.json")
	data, err := os.ReadFile(credsPath)
	if os.IsNotExist(err) {
		return credentials{}, nil
	}
	if err != nil {
		return credentials{}, err
	}

	var creds credentials
	if err := json.Unmarshal(data, &creds); err != nil {
		return credentials{}, fmt.Errorf("parsing %s: %w", credsPath, err)
	}
	return creds, nil
}

func writeCredentials(dataDir string, creds credentials) error {
	runtimeDir := filepath.Join(dataDir, "runtime")
	if err := os.MkdirAll(runtimeDir, 0o700); err != nil {
		return err
	}

	encoded, err := json.Marshal(creds)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(runtimeDir, "credentials.json"), encoded, 0o600)
}

func randomSecret(size int) (string, error) {
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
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

func envInt(key string, fallback int) int {
	if value, ok := os.LookupEnv(key); ok {
		n, err := strconv.Atoi(value)
		if err != nil {
			return -1
		}
		return n
	}
	return fallback
}
