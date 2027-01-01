package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ui-compare/internal/capture"
	"ui-compare/internal/comparison"
	"ui-compare/internal/fixtures"
)

func liveRunDir(t *testing.T, root string) string {
	t.Helper()
	dirs, err := filepath.Glob(filepath.Join(root, "UICompare-*"))
	if err != nil || len(dirs) != 1 {
		t.Fatalf("expected one task: %v %v", dirs, err)
	}
	return dirs[0]
}

func liveResult(t *testing.T, dir string) comparison.Result {
	t.Helper()
	var result comparison.Result
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil || json.Unmarshal(data, &result) != nil {
		t.Fatal("invalid manifest", err)
	}
	if _, err = os.Stat(filepath.Join(dir, "report.html")); err != nil {
		t.Fatal(err)
	}
	return result
}

func assertNoShots(t *testing.T, dir string) {
	t.Helper()
	if err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && (filepath.Ext(path) == ".png" || d.Name() == "snapshot.json") {
			t.Errorf("unexpected evidence %s", d.Name())
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverArgs(t *testing.T) {
	var out bytes.Buffer
	if runCLI(t.Context(), []string{"discover", "--help"}, &out) != 0 || !strings.Contains(out.String(), "--config") {
		t.Fatal("missing help")
	}
	for _, args := range []string{"", "--demo --config scene", "--demo --auto", "--config", "--demo --threshold nan", "--config file --cdp-port wrong", "--demo --unknown-secret", "--config --demo"} {
		out.Reset()
		var stderr bytes.Buffer
		if runLiveCLI(t.Context(), append([]string{"discover"}, strings.Fields(args)...), nil, &out, &stderr) != 2 || out.Len() != 0 || !strings.Contains(stderr.String(), "用法") || strings.Contains(stderr.String(), "unknown-secret") {
			t.Fatalf("unexpected parse result %q", args)
		}
	}
}

func TestDiscoverErrors(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "secret.json")
	if err := os.WriteFile(bad, []byte(`{"scenario":"invalid","before":"https://u:secret@test.invalid/","after":"https://test.invalid/"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, args, input, reason string
		code                      int
	}{
		{"invalid", "--config " + bad, "", "账号", 1},
		{"missing", "--config secret.json", "", "无法读取", 1},
		{"threshold", "--demo --threshold=-2", "", "阈值", 1},
		{"port", "--config examples/demo.json --cdp-port=65536", "", "端口", 1},
		{"demoCDP", "--demo --cdp-port 123", "", "演示模式", 1},
		{"reject", "--config examples/demo.json --cdp-port 123", "n\n", "未确认", 1},
		{"eof", "--config examples/demo.json --cdp-port 123", "", "交互确认", 1},
		{"quit", "--config examples/demo.json --cdp-port 123", "q\n", "取消", 130},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			var out, stderr bytes.Buffer
			args := strings.Fields(tc.args)
			if tc.name == "invalid" {
				args = []string{"--config", bad}
			}
			code := runLiveCLI(t.Context(), append([]string{"discover", "--output", root}, args...), strings.NewReader(tc.input), &out, &stderr)
			dir := liveRunDir(t, root)
			result := liveResult(t, dir)
			status := "failed"
			if tc.code == 130 {
				status = "cancelled"
			}
			if code != tc.code || !strings.Contains(stderr.String(), tc.reason) || !strings.Contains(out.String(), dir) || result.Status != status || result.Scenario != "discover" || result.Verdict != "unknown" || strings.Contains(out.String()+stderr.String()+strings.Join(result.Errors, ""), "secret") {
				t.Fatalf("code %d %s %s", code, out.String(), stderr.String())
			}
			assertNoShots(t, dir)
		})
	}
}

func TestLiveInterrupt(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, w := io.Pipe()
	defer w.Close()
	done := make(chan int, 1)
	root := t.TempDir()
	go func() {
		done <- runLiveCLI(ctx, []string{"discover", "--config", "examples/demo.json", "--cdp-port", "123", "--output", root}, r, io.Discard, io.Discard)
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case code := <-done:
		if code != 130 || liveResult(t, liveRunDir(t, root)).Status != "cancelled" {
			t.Fatal("did not cancel")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("blocked on stdin")
	}
}

func localCLI(t *testing.T) {
	t.Helper()
	if os.Getenv("UI_COMPARE_EDGE") != "1" {
		t.Skip("requires isolated local Edge")
	}
	t.Chdir(t.TempDir())
}

// Delay the simulated Enter until both disposable windows can load the fixture.
type loginInput struct {
	io.Reader
	first bool
}

func (in *loginInput) Read(p []byte) (int, error) {
	if !in.first {
		in.first = true
		time.Sleep(time.Second)
	}
	return in.Reader.Read(p)
}

func TestLocalCLIDiscoverPending(t *testing.T) {
	localCLI(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<!doctype html><title>synthetic</title>")
		if r.URL.Path == "/before" {
			fmt.Fprint(w, `<div style="overflow:auto;width:300px;height:150px"><main style="height:500px">only</main></div>`)
		}
	}))
	defer site.Close()
	scene := fmt.Sprintf(`{"scenario":"pending","before":"%s/before","after":"%s/after"}`, site.URL, site.URL)
	if err := os.WriteFile("scene.json", []byte(scene), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	code := runLiveCLI(t.Context(), []string{"discover", "--config=scene.json"}, &loginInput{Reader: strings.NewReader("\nYES\n")}, &out, &out)
	dir := liveRunDir(t, "output")
	assertNoShots(t, dir)
	cfg, err := capture.ReadConfig(filepath.Join(dir, "scene.auto.local.json"))
	if code != 2 || err != nil || len(cfg.Pending) != 1 || cfg.Pending[0].Category != "removed" {
		t.Fatalf("code %d: %v %s", code, err, out.String())
	}
	// Directly reuse the exported pending target, without discovery. Single
	// evidence must remain reviewable and can never count as a complete match.
	root := t.TempDir()
	out.Reset()
	code = runLiveCLI(t.Context(), []string{"capture", filepath.Join(dir, "scene.auto.local.json"), "--output", root}, &loginInput{Reader: strings.NewReader("\nYES\n")}, &out, &out)
	result := liveResult(t, liveRunDir(t, root))
	if code != 2 || result.ComparisonStatus != "review" || result.SingleCounts["removed"] != 1 || strings.Contains(out.String(), "区域配置") {
		t.Fatalf("expected unpaired evidence: %d %s %v %s", code, result.ComparisonStatus, result.Errors, out.String())
	}
}

func TestLocalCLIDiscover(t *testing.T) {
	localCLI(t)
	site, err := fixtures.New(false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer site.Close()
	config := fmt.Sprintf(`{"scenario":"local","before":%q,"after":%q,"allow":[%q],"regions":[],"state":{"selector":"#secret"},"valueMasks":{"rules":["secret"]}}`, site.Before, site.After, site.Allow[0])
	if err = os.WriteFile("scene.json", []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile("denied.json", []byte(strings.Replace(config, fmt.Sprintf("%q", site.Allow[0]), "", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, args, input string
		code              int
	}{
		{"demo", "--demo", "", 0},
		{"config", "--config scene.json", "\ny\nYES\n", 0},
		{"refuse", "--config scene.json", "\nn\n", 1},
		{"noAllow", "--config denied.json", "\ny\nYES\n", 1},
		{"quit", "--config scene.json", "\ny\nq\n", 130},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			var out bytes.Buffer
			ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
			defer cancel()
			code := runLiveCLI(ctx, append([]string{"discover", "--output", root}, strings.Fields(tc.args)...), &loginInput{Reader: strings.NewReader(tc.input)}, &out, &out)
			dir := liveRunDir(t, root)
			if code != tc.code || strings.Contains(out.String(), "secret") {
				t.Fatalf("code %d: %s", code, out.String())
			}
			assertNoShots(t, dir)
			if code != 0 {
				liveResult(t, dir)
				return
			}
			if !strings.Contains(out.String(), "匹配 1 对") || !strings.Contains(out.String(), "2 个子框架") {
				t.Fatal(out.String())
			}
			for _, name := range []string{"manifest.json", "report.html"} {
				if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
					t.Fatal("unexpected comparison")
				}
			}
			for _, name := range []string{"discovery.json", "scene.auto.local.json"} {
				data, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil || !json.Valid(data) || bytes.Contains(data, []byte("secret")) {
					t.Fatalf("unexpected %s", name)
				}
			}
			if tc.name == "demo" {
				cfg, err := capture.ReadConfig(filepath.Join(dir, "scene.auto.local.json"))
				if err != nil || len(cfg.Regions) != 1 || cfg.Regions[0].Before.Insets != [4]int{40, 100, 0, 0} {
					t.Fatal("invalid exported scene", err)
				}
			}
		})
	}
}
