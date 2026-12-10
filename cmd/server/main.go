// cmd/server is the daily-use entrypoint: it runs the same bootstrap as
// cmd/setup (idempotent — no separate setup step is required) and then
// serves the schema-management, generic CRUD, and auth APIs.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/CyanStudiosDesign/Go-Backend/internal/auth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/bootstrap"
	"github.com/CyanStudiosDesign/Go-Backend/internal/collectionauth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/config"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/handlers"
	"github.com/CyanStudiosDesign/Go-Backend/internal/projectauth"
	"github.com/CyanStudiosDesign/Go-Backend/web"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg, err := config.Load(nil)
	if err != nil {
		return fmt.Errorf("config: %w", err)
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

	authSvc := auth.New(db.DB())
	if err := collectionauth.Configure(cfg.JWTSecret, cfg.JWTTTL); err != nil {
		return fmt.Errorf("collection auth: %w", err)
	}
	projectAuthSvc, err := projectauth.New(db.DB(), cfg.JWTSecret, cfg.JWTTTL)
	if err != nil {
		return fmt.Errorf("project auth: %w", err)
	}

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
	mux.Handle("/tables", authSvc.RequireAuth(schema))
	mux.Handle("/tables/", authSvc.RequireAuth(schema))
	mux.Handle("/", web.Handler())

	addr := net.JoinHostPort(cfg.HTTPHost, strconv.Itoa(cfg.HTTPPort))

	srv := &http.Server{
		Addr:    addr,
		Handler: cors(cfg.AllowedOrigins, mux),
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

func cors(allowedOrigins []string, next http.Handler) http.Handler {
	allowed := make(map[string]bool, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		allowed[origin] = true
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")

		if allowed[origin] {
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
