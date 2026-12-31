package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmbeddedAssets(t *testing.T) {
	handler := assets()
	for _, tc := range []struct {
		method, path string
		code         int
		contains     string
	}{
		{"GET", "/", 200, `src="./app.js"`},
		{"GET", "/app.js", 200, "/api/scenarios"},
		{"GET", "/app.css", 200, ".sides"},
		{"GET", "/api/scenarios", 200, "edge-nested-frame"},
		{"POST", "/api/scenarios", 405, ""},
		{"GET", "/examples/scene.json", 404, ""},
		{"GET", "/examples/orders/after.html", 404, ""},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.contains) {
				t.Fatalf("%s %s: status=%d, size=%d", tc.method, tc.path, w.Code, w.Body.Len())
			}
		})
	}
}
