package web

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDashboardRouting(t *testing.T) {
	_, indexErr := fs.Stat(assets, "dist/index.html")
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/api/missing", 404},
		{"GET", "/auth/missing", 404},
		{"GET", "/tables", 404},
		{"GET", "/health", 404},
		{"GET", "/_app/missing.js", 404},
		{"GET", "/.keep", 404},
		{"POST", "/login", 405},
	} {
		w := httptest.NewRecorder()
		Handler().ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.status {
			t.Errorf("%s %s: got %d, want %d", tc.method, tc.path, w.Code, tc.status)
		}
	}
	want := http.StatusOK
	if indexErr != nil {
		want = http.StatusServiceUnavailable
	}
	for _, route := range []string{"/", "/login", "/collections/notes", "/authentication/users"} {
		w := httptest.NewRecorder()
		Handler().ServeHTTP(w, httptest.NewRequest("GET", route, nil))
		if w.Code != want {
			t.Errorf("%s: got %d, want %d", route, w.Code, want)
		}
	}
}
