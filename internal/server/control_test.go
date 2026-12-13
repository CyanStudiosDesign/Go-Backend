package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRuntimeControl(t *testing.T) {
	token := strings.Repeat("a", 64)
	for _, test := range []struct {
		method, peer, provided, configured string
		status                             int
		stop                               bool
	}{
		{"POST", "127.0.0.1:1", token, token, 202, true},
		{"POST", "[::1]:1", token, token, 202, true},
		{"POST", "203.0.113.1:1", token, token, 404, false},
		{"POST", "127.0.0.1:1", "wrong", token, 404, false},
		{"GET", "127.0.0.1:1", token, token, 404, false},
		{"POST", "127.0.0.1:1", token, "", 404, false},
	} {
		called := false
		h := runtimeControl(http.NotFoundHandler(), test.configured, func() { called = true })
		req := httptest.NewRequest(test.method, "/_cyan/control/stop", nil)
		req.RemoteAddr = test.peer
		req.Header.Set("X-Cyan-Control", test.provided)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != test.status || called != test.stop {
			t.Fatalf("unexpected control response for %+v: %d, %v", test, w.Code, called)
		}
	}
}
