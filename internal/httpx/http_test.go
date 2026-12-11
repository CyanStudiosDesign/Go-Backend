package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestJSONBodyLimitsAndSingleValue(t *testing.T) {
	for _, body := range []string{`{"x":1} {"x":2}`, `{"x":1,"unexpected":true}`, strings.Repeat(" ", 1<<20) + `{"x":1}`} {
		w := httptest.NewRecorder()
		var value struct {
			X int `json:"x"`
		}
		if ReadJSON(w, httptest.NewRequest("POST", "/", strings.NewReader(body)), &value) {
			t.Fatal("invalid body accepted")
		}
	}
}

func TestRateLimitSeparatesClientsAndBoundsRequests(t *testing.T) {
	h := RateLimit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), 1, time.Minute)
	for i, ip := range []string{"127.0.0.1:1", "127.0.0.1:2", "127.0.0.2:1"} {
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr = ip
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		want := 204
		if i == 1 {
			want = 429
		}
		if w.Code != want {
			t.Fatalf("request %d status %d", i, w.Code)
		}
	}
}

func TestDisabledLimitAndRetryWindow(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	h := RateLimit(next, 0, time.Second)
	for i := 0; i < 3; i++ {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		if w.Code != 204 {
			t.Fatal("disabled limit blocked")
		}
	}
	h = RateLimit(next, 1, 2*time.Second)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 429 || w.Header().Get("Retry-After") != "2" {
		t.Fatalf("unexpected rate response %d %s", w.Code, w.Header().Get("Retry-After"))
	}
}
