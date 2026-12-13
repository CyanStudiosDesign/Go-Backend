package server

import (
	"crypto/subtle"
	"net"
	"net/http"
)

// The random control token is generated per CLI process, never returned by health
// or status. Windows uses this loopback-only endpoint instead of forced termination.
func runtimeControl(next http.Handler, token string, stop func()) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/_cyan/control/stop" {
			next.ServeHTTP(w, r)
			return
		}
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		if r.Method != http.MethodPost || len(token) != 64 || err != nil || ip == nil || !ip.IsLoopback() || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Cyan-Control")), []byte(token)) != 1 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusAccepted)
		stop()
	})
}
