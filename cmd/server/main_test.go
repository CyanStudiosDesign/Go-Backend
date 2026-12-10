package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAdminCookieWritesRejectUntrustedBrowserOrigins(t *testing.T) {
	h := cors([]string{"https://frontend.example.com"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, tc := range []struct {
		origin string
		status int
	}{
		{"https://attacker.example", 403}, {"null", 403}, {"https://frontend.example.com", 204}, {"https://api.example.com", 204}, {"", 204},
	} {
		r := httptest.NewRequest("POST", "https://api.example.com/tables", nil)
		r.Header.Set("Origin", tc.origin)
		r.AddCookie(&http.Cookie{Name: "session", Value: "test"})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("origin %q: got %d", tc.origin, w.Code)
		}
	}
}
