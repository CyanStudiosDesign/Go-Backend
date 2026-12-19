package main

import (
	"github.com/CyanStudiosDesign/Go-Backend/internal/server"
	"log/slog"
	"net/http"
	"os"
)

func main() {
	run := server.Run
	if len(os.Args) == 3 && os.Args[1] == "--local-proxy" {
		run = func() error { return serveLocalProxy(os.Args[2]) }
	}
	if err := run(); err != nil {
		slog.Error("server stopped with error", "error", err)
		os.Exit(1)
	}
}
func cors(origins []string, next http.Handler) http.Handler { return server.CORS(origins, next) }
