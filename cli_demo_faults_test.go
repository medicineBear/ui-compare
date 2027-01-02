package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"ui-compare/internal/comparison"
	"ui-compare/internal/fixtures"
)

type demoSide struct {
	Frames  []struct{ Depth int }
	Regions []json.RawMessage
}

type demoInventory struct {
	Before, After demoSide
}

func checkInventory(t *testing.T, dir string, dialog bool, before, after [2]int) {
	t.Helper()
	var found demoInventory
	demoFile(t, dir, "discovery.json", &found)
	n := 10
	if dialog {
		n = 2
	}
	for side, data := range map[string]demoSide{"before": found.Before, "after": found.After} {
		want := before
		if side == "after" {
			want = after
		}
		depth := 0
		for _, frame := range data.Frames {
			depth = max(depth, frame.Depth)
		}
		if len(data.Regions) != n || len(data.Frames) != want[0] || depth != want[1] {
			t.Fatalf("%s: %d candidates, %d frames, depth %d", side, len(data.Regions), len(data.Frames), depth)
		}
	}
}

// Change only the local synthetic pages. No production switch can supply
// custom pages or bypass the normal browser and capture checks.
func TestLocalDemoFaults(t *testing.T) {
	if os.Getenv("UI_COMPARE_EDGE") != "1" {
		t.Skip("set UI_COMPARE_EDGE=1 for isolated Edge regressions")
	}
	src, err := filepath.Abs("internal/fixtures/pages.go")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, find, replace, side string
		before, after             [2]int
		dialog, matchOnly         bool
	}{
		{"shallow-match", "actions = 4,", "actions = 3,", "after", [2]int{7, 3}, [2]int{7, 3}, false, true},
		{"shallow-dialog", "actions = 4,", "actions = 3,", "after", [2]int{4, 3}, [2]int{4, 3}, true, false},
		{"count-only", "frame := warehouse", `if side=="before" && key=="west" { depth-- }; frame := warehouse`, "before", [2]int{6, 3}, [2]int{9, 4}, false, true},
		{"depth-only", "frame := warehouse", `if side=="after" { if key=="east" {depth=3} else {depth=5} }; frame := warehouse`, "after", [2]int{7, 3}, [2]int{9, 5}, false, true},
		{"wrong-row", "&& i == 6 {", "&& i == 3 {", "", [2]int{4, 3}, [2]int{5, 4}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if strings.Count(string(data), tc.find) != 1 {
				t.Fatal("fixture changed, update the fault injection")
			}
			build, root := t.TempDir(), t.TempDir()
			overlay, patch := filepath.Join(build, "overlay.json"), filepath.Join(build, "pages.go")
			content, err := json.Marshal(map[string]any{"Replace": map[string]string{src: patch}})
			if err != nil || os.WriteFile(overlay, content, 0600) != nil || os.WriteFile(patch, []byte(strings.Replace(string(data), tc.find, tc.replace, 1)), 0600) != nil {
				t.Fatal("cannot create fixture overlay")
			}
			exe := filepath.Join(build, "UICompare")
			if runtime.GOOS == "windows" {
				exe += ".exe"
			}
			cmd := exec.CommandContext(t.Context(), "go", "build", "-mod=readonly", "-tags", "production", "-overlay", overlay, "-o", exe, ".")
			if b, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("build: %v %s", err, b)
			}
			args := []string{"complex-demo", "--output", root}
			if os.Getenv("UI_COMPARE_EDGE_VISIBLE") != "1" {
				args = append(args, "--headless")
			}
			if tc.dialog {
				args = append(args, "--dialog")
			}
			if tc.matchOnly {
				args = append(args, "--match-only")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			cmd = exec.CommandContext(ctx, exe, args...)
			out, err := cmd.CombinedOutput()
			want := 1
			if tc.side == "" {
				want = 2
			}
			if ctx.Err() != nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want {
				t.Fatalf("expected exit %d, got %v: %s", want, err, out)
			}
			dirs, err := os.ReadDir(root)
			if err != nil || len(dirs) != 1 {
				t.Fatal("expected one evidence directory")
			}
			dir := filepath.Join(root, dirs[0].Name())
			checkInventory(t, dir, tc.dialog, tc.before, tc.after)
			var score fixtures.Score
			demoFile(t, dir, "matching.json", &score)
			demoFile(t, dir, "matching.html", nil)
			var manifest comparison.Result
			demoFile(t, dir, "manifest.json", &manifest)
			if len(score.Correct) != score.Expected || len(score.Wrong) != 0 {
				t.Fatal("unexpected matching regression")
			}
			if tc.side == "" {
				if !score.Passed || manifest.Status != "complete" || manifest.Verdict != "changed" {
					t.Fatal("wrong row must fail visual acceptance only")
				}
				return
			}
			if score.Passed || len(score.Issues) != 1 || !strings.Contains(score.Issues[0], tc.side) || manifest.Status != "failed" || manifest.Verdict != "unknown" {
				t.Fatalf("missing side-specific failure: %+v", score)
			}
			if err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
				if filepath.Ext(path) == ".png" {
					t.Fatal("unexpected screenshot after scoring failure")
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
