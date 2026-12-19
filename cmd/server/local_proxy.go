package main

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"time"
)

type localRoute struct {
	URL      string
	Instance string
	API      bool
}

func serveLocalProxy(file string) error {
	server := &http.Server{
		Addr: "127.0.0.1:80", ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute,
		Handler: localProxyHandler(file),
	}
	return server.ListenAndServe()
}

func localProxyHandler(file string) http.Handler {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	health := &http.Client{Transport: transport, Timeout: time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.ToLower(r.Host)
		if name, _, err := net.SplitHostPort(host); err == nil {
			host = name
		}
		var config struct {
			Token  string
			Routes map[string]localRoute
		}
		data, err := os.ReadFile(file)
		if err != nil || json.Unmarshal(data, &config) != nil {
			http.Error(w, "Cyan proxy configuration unavailable", http.StatusServiceUnavailable)
			return
		}
		if host == "127.0.0.1" && config.Token != "" && r.URL.Path == "/_cyan/proxy/"+config.Token {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		route, ok := config.Routes[host]
		if !ok || !strings.HasSuffix(host, ".localhost") || r.Method == http.MethodConnect ||
			strings.HasPrefix(r.URL.Path, "/_cyan/") ||
			(route.API && r.URL.Path != "/api" && !strings.HasPrefix(r.URL.Path, "/api/")) {
			http.NotFound(w, r)
			return
		}
		target, err := url.Parse(route.URL)
		if err != nil || target.Scheme != "http" || target.User != nil ||
			(target.Hostname() != "127.0.0.1" && target.Hostname() != "::1") ||
			target.Port() == "" || target.Port() == "80" || route.Instance == "" {
			http.Error(w, "Invalid Cyan backend route", http.StatusBadGateway)
			return
		}
		probe, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target.Scheme+"://"+target.Host+"/health", nil)
		if err != nil {
			http.Error(w, "Invalid Cyan backend route", http.StatusBadGateway)
			return
		}
		response, err := health.Do(probe)
		if err != nil {
			http.Error(w, "Cyan backend is unavailable", http.StatusBadGateway)
			return
		}
		response.Body.Close()
		if response.StatusCode != http.StatusOK || response.Header.Get("X-Cyan-Instance") != route.Instance {
			http.Error(w, "Cyan backend instance is unavailable", http.StatusBadGateway)
			return
		}
		proxy := httputil.ReverseProxy{
			Transport: transport,
			Rewrite: func(request *httputil.ProxyRequest) {
				request.SetURL(target)
				request.Out.Host = request.In.Host
				request.SetXForwarded()
				request.Out.Header.Del("X-Cyan-Control")
			},
			ModifyResponse: func(response *http.Response) error {
				if response.Header.Get("X-Cyan-Instance") != route.Instance {
					return errors.New("backend instance changed")
				}
				return nil
			},
			ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
				http.Error(w, "Cyan backend is unavailable", http.StatusBadGateway)
			},
		}
		proxy.ServeHTTP(w, r)
	})
}
