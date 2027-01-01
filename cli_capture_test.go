package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ui-compare/internal/comparison"
)

func TestCaptureCLIArgs(t *testing.T) {
	var out bytes.Buffer
	if runCLI(t.Context(), []string{"capture", "--help"}, &out) != 0 || !strings.Contains(out.String(), "--auto") {
		t.Fatal("missing help")
	}
	for _, args := range []string{"", "--auto", "--config scene", "--demo", "a b", "--auto=1 scene", "scene --threshold nan", "scene --cdp-port"} {
		out.Reset()
		if runLiveCLI(t.Context(), append([]string{"capture"}, strings.Fields(args)...), nil, &out, &out) != 2 || !strings.Contains(out.String(), "用法") {
			t.Fatalf("bad parse %q", args)
		}
	}
	f, err := parseLive(false, []string{"--output", "some path", "--auto", "scene.json", "--threshold=255", "--cdp-port", "1234"})
	if err != nil || f.config != "scene.json" || f.output != "some path" || !f.auto || f.threshold != 255 || f.port != 1234 {
		t.Fatal("interleaved options")
	}
}

func TestCaptureCLIFailure(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "secret.json")
	if err := os.WriteFile(bad, []byte(`{"scenario":"secret","before":"https://example.invalid","after":"https://example.invalid","requiresValueMasks":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args          []string
		input, reason string
		code          int
	}{
		{[]string{bad, "--auto"}, "", "遮挡", 1},
		{[]string{"examples/demo.json", "--threshold", "256"}, "", "阈值", 1},
		{[]string{"examples/demo.json", "--cdp-port", "0"}, "", "端口", 1},
		{[]string{"examples/demo.json", "--cdp-port", "1234"}, "q\n", "取消", 130},
	} {
		root := t.TempDir()
		var out, stderr bytes.Buffer
		code := runLiveCLI(t.Context(), append([]string{"capture", "--output", root}, tc.args...), strings.NewReader(tc.input), &out, &stderr)
		dir := liveRunDir(t, root)
		r := liveResult(t, dir)
		if code != tc.code || r.Verdict != "unknown" || r.Scenario != "capture" || !strings.Contains(stderr.String(), tc.reason) || strings.Contains(out.String()+stderr.String()+strings.Join(r.Errors, ""), "secret") {
			t.Fatalf("code %d %s", code, stderr.String())
		}
		assertNoShots(t, dir)
	}
}

// Only the temporary profiles created in localCLI visit this loopback site.
// The synthetic text must be matched by rule number and kept out of reports.
func TestLocalCLICapture(t *testing.T) {
	localCLI(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		color := "teal"
		if r.URL.Path == "/after" {
			color = "tomato"
		}
		fmt.Fprintf(w, `<!doctype html><title>synthetic</title>
		<style>.grid{width:300px;height:150px;overflow:auto}main{height:245px}i{position:relative;left:40px;top:40px;display:block;width:20px;height:20px;background:%s}</style>
		<h3>synthetic-state</h3><p id="anchor">mask-me</p><div>private-rule</div>
		<div class="grid"><main><i></i></main></div>`, color)
	}))
	defer site.Close()
	for _, tc := range []struct {
		name, extra, region string
		auto                bool
		code                int
	}{
		{"configured", `,"regions":[{"key":"Manual","selector":".grid"}]`, "Manual", false, 0},
		{"auto", `,"regions":[{"key":"Absent","selector":"#absent"}]`, "Auto-R001", true, 0},
		{"implicit", "", "Auto-R001", false, 0},
		{"viewport", `,"regions":[]`, "", false, 2},
		{"mask", "", "", false, 1},
		{"state", "", "", false, 1},
		{"cancel", "", "", false, 130},
	} {
		t.Run(tc.name, func(t *testing.T) {
			anchor, state := "#anchor", "h3"
			if tc.name == "mask" {
				anchor = "#missing"
			}
			if tc.name == "state" {
				state = "#missing"
			}
			scene := fmt.Sprintf(`{"scenario":"local","before":"%s/before?secret=one#hidden","after":"%s/after?secret=two#hidden","state":{"selector":%q},"masks":[{"selector":%q}],"valueMasks":{"rules":["private-rule"]}%s}`, site.URL, site.URL, state, anchor, tc.extra)
			if err := os.WriteFile("scene.json", []byte(scene), 0600); err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			args := []string{"capture", "--output", root, "scene.json", "--threshold", "15"}
			if tc.auto {
				args = append(args, "--auto")
			}
			replies := "\nYES\n"
			if tc.name == "cancel" {
				replies = "\nyes\nq\n"
			}
			var out bytes.Buffer
			ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
			defer cancel()
			code := runLiveCLI(ctx, args, &loginInput{Reader: strings.NewReader(replies)}, &out, &out)
			dir := liveRunDir(t, root)
			if code != tc.code {
				t.Fatalf("code %d: %s", code, out.String())
			}
			r := liveResult(t, dir)
			if data, err := os.ReadFile("scene.json"); err != nil || string(data) != scene {
				t.Fatal("source changed")
			}
			if err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() || filepath.Ext(path) == ".png" {
					return err
				}
				data, err := os.ReadFile(path)
				for _, secret := range []string{"secret=", "#hidden", "private-rule", "synthetic-state", "#anchor", ".grid"} {
					if bytes.Contains(data, []byte(secret)) || strings.Contains(out.String(), secret) {
						t.Fatalf("sensitive output %s", d.Name())
					}
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if code == 1 || code == 130 {
				assertNoShots(t, dir)
				if r.Verdict != "unknown" || (code == 130) != (r.Status == "cancelled") {
					t.Fatal("incorrect failure manifest")
				}
				return
			}
			if !strings.Contains(out.String(), filepath.Join(dir, "report.html")) || r.Threshold != 15 || r.Scenario != "local" {
				t.Fatal("missing report/metadata")
			}
			_, err := os.Stat(filepath.Join(dir, "scene.auto.local.json"))
			if (err == nil) != (tc.region == "Auto-R001") {
				t.Fatal("unexpected discovery mode")
			}
			if tc.region == "" {
				if r.Status != "partial" || len(r.Regions) != 1 {
					t.Fatal("expected viewport only")
				}
			} else if r.Status != "complete" || r.Verdict != "changed" || len(r.Regions) != 2 || !slices.ContainsFunc(r.Regions, func(row *comparison.Row) bool {
				return row.Key == tc.region && row.Changed != nil && *row.Changed == 400
			}) {
				for _, row := range r.Regions {
					t.Log(row.Key, row.Boxes, row.Comparable, row.Issues)
					if row.Changed != nil {
						t.Log(*row.Changed)
					}
				}
				t.Fatalf("unexpected comparison %s %s %v", r.Status, r.Verdict, r.Errors)
			}
			for _, side := range []string{"before", "after"} {
				if stats := r.ValueMasks[side]; stats == nil || !slices.Equal(stats.Hits, []int{1}) {
					t.Fatal("missing redaction hits")
				}
				if _, err := os.Stat(filepath.Join(dir, side, "snapshot.json")); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
