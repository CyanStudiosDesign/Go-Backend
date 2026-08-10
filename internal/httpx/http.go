// Package httpx holds small JSON request/response helpers shared by
// internal/handlers and internal/auth, kept separate from both so neither
// has to import the other.
package httpx

import (
	"encoding/json"
	"net/http"
)

func WriteJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func WriteError(w http.ResponseWriter, status int, message string) {
	WriteJSON(w, status, map[string]string{"error": message})
}

// ReadJSON decodes the request body into destination, rejecting unknown
// fields. On failure it writes a 400 response itself and returns false.
func ReadJSON(w http.ResponseWriter, r *http.Request, destination any) bool {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(destination); err != nil {
		WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}

	return true
}
