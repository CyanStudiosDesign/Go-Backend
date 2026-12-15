// cmd/server is the daily-use entrypoint: it runs the same bootstrap as
// cmd/setup (idempotent — no separate setup step is required) and then
// serves the schema-management, generic CRUD, and auth APIs.
package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/CyanStudiosDesign/Go-Backend/internal/auth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/automation"
	"github.com/CyanStudiosDesign/Go-Backend/internal/bootstrap"
	"github.com/CyanStudiosDesign/Go-Backend/internal/collectionauth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/config"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/handlers"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"github.com/CyanStudiosDesign/Go-Backend/internal/mailer"
	"github.com/CyanStudiosDesign/Go-Backend/internal/observability"
	"github.com/CyanStudiosDesign/Go-Backend/internal/projectauth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/projectscripts"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/extensions"
	"github.com/CyanStudiosDesign/Go-Backend/web"
)

func Run() error {
	cfg, err := config.Load(nil)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	logFile, err := observability.Configure(filepath.Join(cfg.DataDir, "logs"))
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	log.Printf("bootstrapping (mode=%s)...", cfg.Mode)

	result, err := bootstrap.Ensure(ctx, cfg)
	if err != nil {
		return fmt.Errorf("bootstrap: %w", err)
	}

	if result.Cluster != nil {
		defer func() {
			if err := result.Cluster.Stop(); err != nil {
				log.Println("stopping embedded postgres:", err)
			}
		}()
	}
	defer db.Close()

	if err := db.EnsureApplicationTables(ctx); err != nil {
		return fmt.Errorf("application features: %w", err)
	}
	authSvc := auth.New(db.DB())
	if err := collectionauth.Configure(cfg.JWTSecret, cfg.JWTTTL); err != nil {
		return fmt.Errorf("collection auth: %w", err)
	}
	projectAuthSvc, err := projectauth.New(db.DB(), cfg.JWTSecret, cfg.JWTTTL)
	if err != nil {
		return fmt.Errorf("project auth: %w", err)
	}
	projectAuthSvc.ConfigureRefresh(cfg.RefreshTTL)
	if err = projectAuthSvc.EnsureSigningKey(ctx); err != nil {
		return err
	}
	sender, publicURL, err := mailer.FromEnv()
	if err != nil {
		return fmt.Errorf("email: %w", err)
	}
	if sender != nil {
		projectAuthSvc.ConfigureEmail(sender, publicURL)
	}

	scriptHost := &handlers.ScriptHost{Admin: authSvc, Users: projectAuthSvc, FilesDir: cfg.FilesDir, Secret: cfg.JWTSecret}
	scriptRuntime, err := projectscripts.New(cfg.ProjectDir, scriptHost)
	if err != nil {
		return fmt.Errorf("project extensions: %w", err)
	}
	defer scriptRuntime.Close()
	scriptRuntime.Register()
	for _, name := range extensions.Names() {
		if name == "project" {
			return fmt.Errorf("Go extension name project is reserved for project scripts")
		}
	}
	var jobMailer automation.Sender
	if sender != nil {
		jobMailer = sender
	}
	stopJobs := automation.Start(ctx, db.DB(), jobMailer, cfg.FilesDir)
	defer stopJobs()
	schema := http.NewServeMux()
	handlers.SchemaRoutes(schema)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Cyan-Instance", os.Getenv("GB_INSTANCE_ID"))
		handlers.HealthHandler(w, r)
	})
	authSvc.Routes(mux)
	projectAuthSvc.PublicRoutes(mux)
	projectAuthSvc.AdminRoutes(mux, authSvc.RequireAuth)
	collectionauth.Routes(mux)
	handlers.ProtectedAPIRoutes(mux, authSvc, projectAuthSvc)
	if err := handlers.FileRoutes(mux, authSvc, projectAuthSvc, cfg.FilesDir); err != nil {
		return fmt.Errorf("file storage: %w", err)
	}
	handlers.AdminOperations(mux, authSvc, cfg, logFile)
	handlers.PlatformRoutes(mux, authSvc)
	handlers.AttachManagedFile(mux, authSvc, cfg.FilesDir)
	handlers.AutomationRoutes(mux, authSvc)
	handlers.DeveloperTools(mux, authSvc)
	stopBuckets, err := handlers.BucketRoutes(ctx, mux, authSvc, projectAuthSvc, cfg.FilesDir, cfg.JWTSecret)
	if err != nil {
		return fmt.Errorf("bucket storage: %w", err)
	}
	defer stopBuckets()
	stopRealtime, err := handlers.RealtimeRoutes(ctx, mux, db.ConnectionDSN(), authSvc, projectAuthSvc)
	if err != nil {
		return fmt.Errorf("realtime: %w", err)
	}
	defer stopRealtime()
	if err = extensions.Mount(mux, db.DB(), authSvc.RequireAuth, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, err := projectAuthSvc.Validate(r.Context(), projectauth.BearerToken(r))
			if err != nil {
				httpx.WriteError(w, 401, "user authentication required")
				return
			}
			next.ServeHTTP(w, r.WithContext(extensions.WithUserID(r.Context(), user.ID)))
		})
	}, func(name string) (extensions.Setting, error) {
		settings, err := db.GetProjectSettings()
		if err != nil {
			return extensions.Setting{}, err
		}
		setting := settings.Extensions[name]
		return extensions.Setting{Enabled: setting.Enabled, Config: setting.Config}, nil
	}); err != nil {
		return err
	}
	mux.Handle("/tables", authSvc.RequireAuth(schema))
	mux.Handle("/tables/", authSvc.RequireAuth(schema))
	mux.Handle("/", web.Handler())

	addr := net.JoinHostPort(cfg.HTTPHost, strconv.Itoa(cfg.HTTPPort))

	srv := &http.Server{
		Addr:              addr,
		Handler:           runtimeControl(observability.Requests(CORS(cfg.AllowedOrigins, requestLimits(handlers.Maintenance(authSvc, handlers.WithFileStorage(cfg.FilesDir, scriptRuntime.Handler(mux))), cfg))), os.Getenv("GB_CONTROL_TOKEN"), stop, scriptRuntime.ControlHandler()),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		MaxHeaderBytes:    1 << 20,
		IdleTimeout:       60 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		log.Printf("Dashboard and API running at http://%s", addr)
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("server: %w", err)
		}
	case <-ctx.Done():
		log.Println("shutting down...")

		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Println("server shutdown:", err)
			_ = srv.Close()
		}
	}
	return nil
}

func authLimits(next http.Handler) http.Handler {
	return requestLimits(next, &config.Config{AuthRateLimit: 30, RateWindow: time.Minute})
}
func requestLimits(next http.Handler, cfg *config.Config) http.Handler {
	apiLimited := httpx.RateLimit(next, cfg.APIRateLimit, cfg.RateWindow)
	downstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			apiLimited.ServeHTTP(w, r)
		} else {
			next.ServeHTTP(w, r)
		}
	})
	limited := httpx.RateLimit(downstream, cfg.AuthRateLimit, cfg.RateWindow)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && (r.URL.Path == "/auth/login" || strings.HasPrefix(r.URL.Path, "/api/auth/") || strings.Contains(r.URL.Path, "/auth/login") || strings.Contains(r.URL.Path, "/auth/register")) {
			limited.ServeHTTP(w, r)
		} else {
			downstream.ServeHTTP(w, r)
		}
	})
}

func CORS(allowedOrigins []string, next http.Handler) http.Handler {
	allowed := make(map[string]bool, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		allowed[origin] = true
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if _, err := r.Cookie(auth.CookieName); err == nil && !allowed[origin] {
				parsed, parseErr := url.Parse(origin)
				if parseErr != nil || parsed.Host != r.Host || (parsed.Scheme != "http" && parsed.Scheme != "https") {
					httpx.WriteError(w, http.StatusForbidden, "untrusted origin for admin session request")
					return
				}
			}
		}

		if allowed[origin] {
			w.Header().Set("Access-Control-Expose-Headers", "X-Total-Count, X-Page, X-Per-Page, X-Total-Pages")
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}
