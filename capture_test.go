package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ui-compare/internal/edge"
	"ui-compare/internal/fixtures"
)

func liveRequest(t *testing.T, h http.Handler, action, body string, code int) liveState {
	t.Helper()
	method := http.MethodPost
	if body == "" {
		method = http.MethodGet
	}
	req := httptest.NewRequest(method, "/api/capture"+action, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != code || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "sensitive-value") {
		t.Fatalf("invalid response for %s: %d", action, w.Code)
	}
	var state liveState
	if code == 200 && json.Unmarshal(w.Body.Bytes(), &state) != nil {
		t.Fatal("invalid live state")
	}
	return state
}

func TestDesktopCaptureRequests(t *testing.T) {
	d := newDesktopAt(t.TempDir())
	t.Cleanup(d.shutdown)
	h := d.assets()
	dir := t.TempDir()
	d.live.pick = func(field string) (string, error) {
		if field != "output" {
			t.Fatal("wrong dialog")
		}
		return dir, nil
	}
	if s := liveRequest(t, h, "", "", 200); s.Threshold != 12 || s.Scope != "auto" || s.Running || s.Preview != nil {
		t.Fatal("invalid initial state")
	}
	liveRequest(t, h, "/open", "{}", 400)
	liveRequest(t, h, "/output", `{"output":"sensitive-value"}`, 400)
	liveRequest(t, h, "/run", "null", 400)
	liveRequest(t, h, "/run", strings.Repeat(" ", 257<<10)+"{}", 400)
	liveRequest(t, h, "/run", "{}{}", 400)
	liveRequest(t, h, "/run", "{}", 400)
	liveRequest(t, h, "/preview/before?revision=2", "", 404)
	liveRequest(t, h, "/confirm", `{"revision":2}`, 409)
	liveRequest(t, h, "/repick", `{"revision":2,"side":"before"}`, 409)
	liveRequest(t, h, "/discard", `{"revision":2}`, 409)
	liveRequest(t, h, "/cancel", "{}", 200)
	liveRequest(t, h, "/command", "{}", 404)
	if s := liveRequest(t, h, "/output", "{}", 200); s.Output != dir {
		t.Fatal("native selection not used")
	}
	const base = `{"before":"a","after":"b","confirmed":true,"review":"r","threshold":12,"scope":"manual","ignoreTime":"off","valueMasks":{"dates":false,"rules":["sensitive-value"]}}`
	for _, name := range []string{"../sensitive-value", "CON.txt", "a."} {
		liveRequest(t, h, "/run", strings.Replace(base, "{", `{"runName":"`+name+`",`, 1), 400)
	}
	for _, change := range [][2]string{{"true", "false"}, {"manual", "custom"}, {`"b"`, `"a"`}, {"12", "256"}, {"off", "invalid"}, {`"ignoreTime":"off"`, `"ignoreTime":"off","defaultMasks":"yes"`}, {"sensitive-value", "{列}"}, {`"rules"`, `"other"`}, {`"review"`, `"path"`}} {
		liveRequest(t, h, "/run", strings.Replace(base, change[0], change[1], 1), 400)
	}
	if !liveRequest(t, h, "/run", base, 200).Running {
		t.Fatal("worker not started")
	}
	<-d.live.done
	if s := liveRequest(t, h, "", "", 200); s.Error == "" || s.Running || s.Result != nil || s.Preview != nil {
		t.Fatal("unconnected task accepted")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("failed preview created evidence")
	}
}

func TestLocalDesktopCapture(t *testing.T) {
	if os.Getenv("UI_COMPARE_EDGE") != "1" {
		t.Skip("set UI_COMPARE_EDGE=1 for isolated Edge integration test")
	}
	site, err := fixtures.New(false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer site.Close()
	manager, access, err := edge.StartDemo(t.Context(), site, true)
	if err != nil {
		t.Fatal(err)
	}
	d := newDesktopAt(t.TempDir())
	d.edge.Shutdown()
	d.edge = manager
	d.live = newLiveTasks(manager, d.live.folders)
	defer d.shutdown()
	dir := t.TempDir()
	d.live.pick = func(string) (string, error) { return dir, nil }
	var opened string
	d.live.open = func(path string) error { opened = path; return nil }
	h := d.assets()
	liveRequest(t, h, "/output", "{}", 200)
	run := func(scope string) {
		req := startCapture{Access: access, Scope: scope, Threshold: new(12), RunName: "订单 01", AutoOpen: true}
		req.IgnoreTime = "off"
		req.ValueMasks.Rules = []string{"sensitive-value"}
		data, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		if !liveRequest(t, h, "/run", string(data), 200).Running {
			t.Fatal("not started")
		}
		liveRequest(t, h, "/output", "{}", 409)
	}
	run("manual")
	for deadline := time.Now().Add(12 * time.Second); ; {
		s := liveRequest(t, h, "", "", 200)
		if strings.Contains(s.Progress.Stage, "点选") {
			break
		}
		if !s.Running || time.Now().After(deadline) {
			t.Fatal("no picker", s.Error)
		}
		time.Sleep(50 * time.Millisecond)
	}
	liveRequest(t, h, "/cancel", "{}", 200)
	select {
	case <-d.live.done:
	case <-time.After(10 * time.Second):
		t.Fatal("cancel queued behind Edge")
	}
	if s := liveRequest(t, h, "", "", 200); s.Error == "" || s.Running || s.Preview != nil {
		t.Fatal("cancel failed")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 || opened != "" {
		t.Fatal("cancelled selection created or opened a report")
	}
	run("page")
	select {
	case <-d.live.done:
	case <-time.After(120 * time.Second):
		t.Fatal("timeout")
	}
	s := liveRequest(t, h, "", "", 200)
	if s.Error != "" || s.Running || s.Result == nil || s.Result.Status != "complete" || s.Result.Regions != 2 || s.Result.Changed < 800 || s.Result.Verdict != "changed" {
		t.Fatalf("desktop capture failed: %s", s.Error)
	}
	if opened != filepath.Join(dir, "订单 01", "report.html") {
		t.Fatal("did not automatically open the named result")
	}
	opened = ""
	liveRequest(t, h, "/open", "{}", 200)
	if opened != s.Result.Report || filepath.Dir(filepath.Dir(opened)) != dir {
		t.Fatal("wrong report")
	}
	if _, err = os.Stat(opened); err != nil {
		t.Fatal("report unavailable")
	}
}
