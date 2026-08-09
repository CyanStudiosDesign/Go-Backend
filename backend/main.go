package main

import (
	"log"
	"net/http"
)

func main() {
	if err := ConnectDB(); err != nil {
		log.Fatal(
			"PostgreSQL connection failed: ",
			err,
		)
	}
	defer db.Close()

	mux := http.NewServeMux()

	// Health
	mux.HandleFunc(
		"GET /health",
		HealthHandler,
	)

	// Table management
	mux.HandleFunc(
		"GET /tables",
		GetTablesHandler,
	)
	mux.HandleFunc(
		"POST /tables",
		CreateTableHandler,
	)
	mux.HandleFunc(
		"DELETE /tables/{name}",
		DeleteTableHandler,
	)

	// Column management
	mux.HandleFunc(
		"GET /tables/{name}/columns",
		GetColumnsHandler,
	)
	mux.HandleFunc(
		"POST /tables/{name}/columns",
		AddColumnsHandler,
	)
	mux.HandleFunc(
		"PATCH /tables/{name}/columns/{column}",
		UpdateColumnHandler,
	)

	// Relationships
	mux.HandleFunc(
		"POST /tables/{name}/relationships",
		CreateRelationshipHandler,
	)

	// Generic CRUD routes for every table
	mux.HandleFunc(
		"GET /api/{collection}",
		GetRowsHandler,
	)
	mux.HandleFunc(
		"POST /api/{collection}",
		AddRowHandler,
	)
	mux.HandleFunc(
		"GET /api/{collection}/{id}",
		GetRowHandler,
	)
	mux.HandleFunc(
		"PATCH /api/{collection}/{id}",
		UpdateRowHandler,
	)
	mux.HandleFunc(
		"DELETE /api/{collection}/{id}",
		DeleteRowHandler,
	)

	log.Println(
		"API running at http://localhost:8080",
	)

	log.Fatal(
		http.ListenAndServe(
			":8080",
			cors(mux),
		),
	)
}

func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(
		func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			origin := r.Header.Get("Origin")

			if origin == "http://localhost:5173" ||
				origin == "http://127.0.0.1:5173" {
				w.Header().Set(
					"Access-Control-Allow-Origin",
					origin,
				)

				w.Header().Set(
					"Vary",
					"Origin",
				)

				w.Header().Set(
					"Access-Control-Allow-Methods",
					"GET, POST, PATCH, DELETE, OPTIONS",
				)

				w.Header().Set(
					"Access-Control-Allow-Headers",
					"Content-Type",
				)
			}

			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}

			next.ServeHTTP(w, r)
		},
	)
}
