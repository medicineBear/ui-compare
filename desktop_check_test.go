package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"ui-compare/internal/edge"
)

func TestCheckAssets(t *testing.T) {
	t.Setenv("FRONTEND_DEVSERVER_URL", "")
	d := newDesktop()
	defer d.shutdown()
	done := make(chan bool, 1)
	assets := checkAssets(d.assets(), done)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		assets.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	assertDone := func(expected bool) {
		t.Helper()
		select {
		case passed := <-done:
			if passed != expected {
				t.Fatal("incorrect self-test outcome")
			}
		default:
			t.Fatal("missing self-test outcome")
		}
	}
	checkState := func(rec *httptest.ResponseRecorder, first string, bound bool) {
		t.Helper()
		var state edge.State
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &state) != nil || len(state.Tabs) != 3 || state.Tabs[0].Key != first || (state.Bound != nil) != bound {
			t.Fatal("incorrect synthetic state")
		}
	}
	scenarios := request("GET", "/api/scenarios", "")
	if scenarios.Code != 200 || scenarios.Body.String() != "[]\n" {
		t.Fatalf("self-test scenario list must be empty: %d %s", scenarios.Code, scenarios.Body.String())
	}
	if unknown := request("GET", "/api/unknown", ""); unknown.Code != 404 {
		t.Fatalf("unexpected API path %d", unknown.Code)
	}
	for _, path := range []string{"/api/masks/list", "/api/edge/connect", "/api/edge/launch", "/api/capture/run"} {
		if request("POST", path, "{}").Code < 400 {
			t.Fatalf("unexpected action %s", path)
		}
	}
	checkState(request("GET", "/api/edge", ""), "a", false)
	request("POST", "/api/self-test/pass", "")
	assertDone(false)
	const correct = `{"before":"c","after":"b"}`
	request("POST", "/api/edge/bind", correct)
	assertDone(false)
	checkState(request("POST", "/api/edge/refresh", "{}"), "c", false)
	request("POST", "/api/edge/bind", `{"before":"b","after":"c"}`)
	assertDone(false)
	checkState(request("POST", "/api/edge/bind", correct), "c", true)
	request("POST", "/api/self-test/pass", "")
	assertDone(true)
	request("POST", "/api/self-test/fail", "")
	assertDone(false)
}

func TestDesktopCheckReport(t *testing.T) {
	dir := t.TempDir()
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, dir)
	}
	if !checkReport(t.Context()) {
		t.Fatal("report verification failed")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("temporary evidence not cleaned up", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if runCLI(ctx, []string{"desktop", "--self-test"}, io.Discard) != 130 {
		t.Fatal("cancelled check succeeded")
	}
	if runCLI(t.Context(), []string{"desktop", "--self-test", "--headless"}, io.Discard) != 1 {
		t.Fatal("invalid arguments accepted")
	}
}

// Run a real binary on the OS main thread. The second build changes just the
// test driver to exercise failure propagation through native window shutdown.
func TestLocalDesktopSelfTest(t *testing.T) {
	if os.Getenv("UI_COMPARE_DESKTOP") != "1" {
		t.Skip("set UI_COMPARE_DESKTOP=1 in a graphical session")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "UICompare")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	build := func(extra ...string) {
		t.Helper()
		args := append([]string{"build", "-mod=readonly", "-tags", "production", "-o", exe}, extra...)
		if data, err := exec.CommandContext(t.Context(), "go", append(args, ".")...).CombinedOutput(); err != nil {
			t.Fatalf("build: %v %s", err, data)
		}
	}
	check := func(want int) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, "desktop", "--self-test")
		cmd.Dir = dir
		b, err := cmd.CombinedOutput()
		if ctx.Err() != nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want || (want == 0 && !bytes.Contains(b, []byte("自检通过"))) {
			t.Fatalf("want exit %d, got %v %s", want, err, b)
		}
	}
	build()
	check(0)
	original, err := filepath.Abs("desktop_check.js")
	if err != nil {
		t.Fatal(err)
	}
	fake, overlay := filepath.Join(dir, "failed.js"), filepath.Join(dir, "overlay.json")
	data, err := json.Marshal(map[string]any{"Replace": map[string]string{original: fake}})
	if err != nil || os.WriteFile(fake, []byte(`void fetch('/api/self-test/fail',{method:'POST'})`), 0600) != nil || os.WriteFile(overlay, data, 0600) != nil {
		t.Fatal("cannot create failure fixture")
	}
	build("-overlay", overlay)
	check(2)
}
