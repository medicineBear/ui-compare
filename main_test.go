package main

import (
	"io/fs"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestEmbeddedAssets(t *testing.T) {
	t.Setenv("FRONTEND_DEVSERVER_URL", "")
	handler := newDesktop().assets()
	index := httptest.NewRecorder()
	handler.ServeHTTP(index, httptest.NewRequest("GET", "/", nil))
	if index.Code != 200 {
		t.Fatalf("GET /: status=%d", index.Code)
	}
	body := index.Body.String()
	script := regexp.MustCompile(`(?i)<script[^>]+src="([^"]+)"`).FindStringSubmatch(body)
	style := regexp.MustCompile(`(?i)<link[^>]+href="([^"]+\.css)"`).FindStringSubmatch(body)
	if len(script) != 2 || len(style) != 2 {
		t.Fatalf("index.html missing hashed script or css: %s", body)
	}

	for _, tc := range []struct {
		method, path string
		code         int
		contains     string
	}{
		{"GET", script[1], 200, "/api/scenarios"},
		{"GET", style[1], 200, ".sides"},
		{"GET", "/api/scenarios", 200, "edge-nested-frame"},
		{"GET", "/api/edge", 200, `"connected":false`},
		{"POST", "/api/scenarios", 405, ""},
		{"GET", "/examples/scene.json", 404, ""},
		{"GET", "/examples/orders/after.html", 404, ""},
		{"GET", "/app.js", 404, ""},
		{"GET", "/app.css", 404, ""},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.contains) {
				t.Fatalf("%s %s: status=%d, size=%d", tc.method, tc.path, w.Code, w.Body.Len())
			}
		})
	}

	if _, err := fs.ReadFile(frontend, "frontend/dist/index.html"); err != nil {
		t.Fatal(err)
	}
}
