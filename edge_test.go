package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEdgeAPI(t *testing.T) {
	d := newDesktop()
	t.Cleanup(d.shutdown)
	h := d.assets()
	for _, tc := range []struct {
		action, body, contentType string
		code                      int
	}{
		{"connect", `{"host":"remote.invalid","port":9222,"confirmed":true}`, "application/json", 400},
		{"connect", `{"port":9222}`, "application/json", 409},
		{"connect", `{"port":65536,"confirmed":true}`, "application/json", 409},
		{"launch", `{"profile":"personal"}`, "application/json", 400},
		{"launch", `{}`, "text/plain", 400},
		{"launch", `{} {}`, "application/json", 400},
		{"launch", `null`, "application/json", 400},
		{"cancel", `{}`, "application/json", 204},
		{"new", `{"url":"https://private.test/"}`, "application/json", 400},
		{"bind", `{"before":"a","after":"b"}`, "application/json", 409},
		{"diagnose", `{"before":"a","after":"b"}`, "application/json", 409},
		{"diagnose", `{"label":"private"}`, "application/json", 400},
		{"probe", `{"before":"a","after":"b"}`, "application/json", 409},
		{"probe", `{"allow":["https://private.test"]}`, "application/json", 400},
		{"probe", `{"expression":"private"}`, "application/json", 400},
		{"focus", `{"targetId":"private"}`, "application/json", 400},
		{"command", `{}`, "application/json", 404},
		{"disconnect", `{}`, "application/json", 200},
	} {
		req := httptest.NewRequest("POST", "/api/edge/"+tc.action, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", tc.contentType)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.code || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "private") {
			t.Errorf("%s: %d %s", tc.action, w.Code, w.Body)
		}
	}
}
