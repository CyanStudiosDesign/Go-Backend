package server

import (
	"crypto/subtle"
	"net"
	"net/http"
)

// The random control token is generated per CLI process, never returned by health
// or status. Windows uses this loopback-only endpoint instead of forced termination.
func runtimeControl(next http.Handler, token string, stop func(), extensions ...http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		extensionPath := r.URL.Path == "/_cyan/control/extensions" || r.URL.Path == "/_cyan/control/extensions/reload"
		if r.URL.Path != "/_cyan/control/stop" && !extensionPath {
			next.ServeHTTP(w, r)
			return
		}
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		if (!extensionPath && r.Method != http.MethodPost || extensionPath && r.Method != "GET" && r.Method != "POST") || len(token) != 64 || err != nil || ip == nil || !ip.IsLoopback() || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Cyan-Control")), []byte(token)) != 1 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if extensionPath {
			if len(extensions) == 0 {
				http.NotFound(w, r)
				return
			}
			extensions[0].ServeHTTP(w, r)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		stop()
	})
}
