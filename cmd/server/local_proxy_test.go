package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalProxyRoutesByProjectAndRejectsStaleInstances(t *testing.T) {
	backend := func(instance string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Cyan-Instance", instance)
			if r.URL.Path != "/health" {
				_, _ = io.WriteString(w, instance+" "+r.Host)
			}
		}))
	}
	shop, inventory := backend("shop"), backend("inventory")
	defer shop.Close()
	defer inventory.Close()
	routes := map[string]localRoute{
		"web.shop.localhost":      {URL: shop.URL, Instance: "shop"},
		"api.shop.localhost":      {URL: shop.URL, Instance: "shop", API: true},
		"web.inventory.localhost": {URL: inventory.URL, Instance: "inventory"},
		"web.stale.localhost":     {URL: inventory.URL, Instance: "previous"},
	}
	config, err := json.Marshal(map[string]any{"Routes": routes})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "routes.json")
	if err = os.WriteFile(file, config, 0o600); err != nil {
		t.Fatal(err)
	}
	proxy := localProxyHandler(file)
	for _, tc := range []struct {
		target string
		code   int
		body   string
	}{
		{"http://web.shop.localhost/login", 200, "shop web.shop.localhost"},
		{"http://web.inventory.localhost/login", 200, "inventory web.inventory.localhost"},
		{"http://api.shop.localhost/api/products", 200, "shop api.shop.localhost"},
		{"http://api.shop.localhost/login", 404, ""},
		{"http://web.shop.localhost/_cyan/control/stop", 404, ""},
		{"http://web.stale.localhost/login", 502, ""},
	} {
		result := httptest.NewRecorder()
		proxy.ServeHTTP(result, httptest.NewRequest(http.MethodGet, tc.target, nil))
		if result.Code != tc.code || (tc.body != "" && result.Body.String() != tc.body) {
			t.Errorf("%s: got %d %q", tc.target, result.Code, result.Body.String())
		}
	}
}
