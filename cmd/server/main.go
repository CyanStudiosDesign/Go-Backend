package main

import (
	"github.com/CyanStudiosDesign/Go-Backend/internal/server"
	"log/slog"
	"net/http"
	"os"
)

func main() {
	if err := server.Run(); err != nil {
		slog.Error("server stopped with error", "error", err)
		os.Exit(1)
	}
}
func cors(origins []string, next http.Handler) http.Handler { return server.CORS(origins, next) }
