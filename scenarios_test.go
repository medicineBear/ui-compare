package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestScenarioListIsEmpty(t *testing.T) {
	for name, handler := range map[string]http.Handler{
		"default": scenarioHandler(),
		"legacy":  scenarioHandler(nil),
	} {
		t.Run(name, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/scenarios", nil))
			if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
				t.Fatalf("unexpected response %d %v", w.Code, w.Header())
			}
			var list []json.RawMessage
			if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
				t.Fatal(err)
			}
			if list == nil || len(list) != 0 {
				t.Fatalf("built-in scenarios must be removed, got %s", w.Body.String())
			}
			for _, legacy := range []string{"orders-auto", "edge-nested-frame", "orders-001", "PRIVATE"} {
				if strings.Contains(w.Body.String(), legacy) {
					t.Fatalf("unexpected legacy scenario %q in response", legacy)
				}
			}
		})
	}
}
