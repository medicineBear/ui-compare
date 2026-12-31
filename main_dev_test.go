//go:build !production

package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDevProxyKeepsScenarioAPI(t *testing.T) {
	vite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("vite-dev:" + r.URL.Path))
	}))
	t.Cleanup(vite.Close)
	t.Setenv("FRONTEND_DEVSERVER_URL", vite.URL)

	handler := newDesktop().assets()

	api := httptest.NewRecorder()
	handler.ServeHTTP(api, httptest.NewRequest(http.MethodGet, "/api/scenarios", nil))
	if api.Code != 200 || !strings.Contains(api.Body.String(), "edge-nested-frame") {
		t.Fatalf("GET /api/scenarios: status=%d body=%s", api.Code, api.Body.String())
	}
	if strings.Contains(api.Body.String(), "vite-dev:") {
		t.Fatal("scenario API was proxied to the frontend dev server")
	}

	state := httptest.NewRecorder()
	handler.ServeHTTP(state, httptest.NewRequest(http.MethodGet, "/api/offline", nil))
	if state.Code != 200 || !strings.Contains(state.Body.String(), `"running":false`) {
		t.Fatal("offline task API was proxied to the frontend dev server")
	}

	edgeState := httptest.NewRecorder()
	handler.ServeHTTP(edgeState, httptest.NewRequest(http.MethodGet, "/api/edge", nil))
	if edgeState.Code != 200 || !strings.Contains(edgeState.Body.String(), `"connected":false`) {
		t.Fatal("Edge API was proxied to the frontend dev server")
	}

	page := httptest.NewRecorder()
	handler.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/src/main.tsx", nil))
	if page.Code != 200 || page.Body.String() != "vite-dev:/src/main.tsx" {
		t.Fatalf("GET /src/main.tsx: status=%d body=%s", page.Code, page.Body.String())
	}

	index := httptest.NewRecorder()
	handler.ServeHTTP(index, httptest.NewRequest(http.MethodGet, "/", nil))
	if index.Code != 200 || index.Body.String() != "vite-dev:/" {
		t.Fatalf("GET /: status=%d body=%s", index.Code, index.Body.String())
	}
}
