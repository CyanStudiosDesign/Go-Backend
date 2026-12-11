// Build: go build -o cyan-server ./examples/custom-server
package main

import (
	"encoding/json"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/backend"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/extensions"
	"log"
	"net/http"
)

type greeting struct{}

func (greeting) Name() string { return "greeting" }
func (greeting) Register(app *extensions.App) error {
	return app.Handle("GET", "/hello", extensions.Authenticated, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		configuration, err := app.Config()
		if err != nil {
			http.Error(w, "configuration unavailable", 503)
			return
		}
		var settings struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(configuration, &settings) != nil {
			http.Error(w, "invalid extension configuration", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"message": settings.Message, "user_id": extensions.UserID(r.Context())})
	}))
}
func main() {
	extensions.Register(greeting{})
	if err := backend.Run(); err != nil {
		log.Fatal(err)
	}
}
