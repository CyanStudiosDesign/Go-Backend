package httpx

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// RateLimit uses peer IPs; forwarded headers are not trusted. A reverse proxy
// should also apply per-client limits when multiple clients share its peer IP.
func RateLimit(next http.Handler, burst int, interval time.Duration) http.Handler {
	if burst <= 0 {
		return next
	}
	type entry struct {
		count int
		until time.Time
	}
	var mu sync.Mutex
	entries := map[string]entry{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			ip = r.RemoteAddr
		}
		now := time.Now()
		mu.Lock()
		if len(entries) > 10000 {
			for key, e := range entries {
				if now.After(e.until) {
					delete(entries, key)
				}
			}
		}
		e := entries[ip]
		if now.After(e.until) {
			e = entry{until: now.Add(interval)}
		}
		blocked := e.count >= burst || (len(entries) >= 20000 && e.count == 0)
		if !blocked {
			e.count++
			entries[ip] = e
		}
		mu.Unlock()
		if blocked {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Max(1, math.Ceil(time.Until(e.until).Seconds())))))
			WriteError(w, http.StatusTooManyRequests, "too many requests; try again later")
			return
		}
		next.ServeHTTP(w, r)
	})
}
