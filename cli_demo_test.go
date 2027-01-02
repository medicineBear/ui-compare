package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ui-compare/internal/comparison"
	"ui-compare/internal/fixtures"
)

func demoCommand(t *testing.T, ctx context.Context, want int, args ...string) string {
	t.Helper()
	root := t.TempDir()
	var out bytes.Buffer
	code := runCLI(ctx, append(args, "--output", root), &out)
	if code != want {
		t.Fatalf("%v returned %d, want %d: %s", args, code, want, out.String())
	}
	dirs, err := os.ReadDir(root)
	if err != nil || len(dirs) != 1 || !dirs[0].IsDir() || !strings.Contains(out.String(), dirs[0].Name()) {
		t.Fatalf("missing unique task dir: %v %s", err, out.String())
	}
	return filepath.Join(root, dirs[0].Name())
}

func demoFile(t *testing.T, dir, name string, v any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || len(data) == 0 {
		t.Fatalf("missing %s: %v", name, err)
	}
	if v != nil {
		if err := json.Unmarshal(data, v); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDemoFlags(t *testing.T) {
	for _, args := range [][]string{
		{"browser-demo", "--login"}, {"browser-demo", "--cdp-port", "9222"}, {"complex-demo", "--auto"},
		{"complex-demo", "--preview", "--match-only"}, {"complex-demo", "--login", "--preview"},
		{"complex-demo", "--ignore-time", "bad"}, {"complex-demo", "--preview", "--threshold", "256"},
		{"browser-demo", "--threshold", "-1"}, {"complex-demo", "--preview", "unexpected"},
	} {
		var out bytes.Buffer
		if runCLI(t.Context(), args, &out) != 1 || !strings.Contains(out.String(), "--match-only") {
			t.Fatalf("accepted %v", args)
		}
	}
	for _, cmd := range []string{"browser-demo", "complex-demo"} {
		var out bytes.Buffer
		if runCLI(t.Context(), []string{cmd, "--help"}, &out) != 0 || !strings.Contains(out.String(), "--headless") {
			t.Fatal(out.String())
		}
	}
}

func TestDemoPreviewAndCancel(t *testing.T) {
	dir := demoCommand(t, t.Context(), 0, "complex-demo", "--preview", "--dialog")
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 2 {
		t.Fatal("preview must create only two HTML files")
	}
	for _, side := range []string{"before", "after"} {
		b, err := os.ReadFile(filepath.Join(dir, side+".html"))
		if err != nil || !bytes.Contains(b, []byte("srcdoc=")) || !bytes.Contains(b, []byte("data-demo-open")) {
			t.Fatal("missing inline orders dialog", err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	dir = demoCommand(t, ctx, 130, "browser-demo", "--headless")
	var r comparison.Result
	demoFile(t, dir, "manifest.json", &r)
	if r.Status != "cancelled" || r.Verdict != "unknown" {
		t.Fatal(r.Status, r.Verdict)
	}
	dir = demoCommand(t, ctx, 130, "complex-demo", "--match-only")
	var cancelled comparison.Result
	demoFile(t, dir, "manifest.json", &cancelled)
	if cancelled.Status != "cancelled" || cancelled.Verdict != "unknown" || len(cancelled.Regions) != 0 {
		t.Fatal("match-only cancellation did not retain a safe terminal state")
	}
}

func TestOrdersAcceptance(t *testing.T) {
	score := fixtures.Score{Passed: true, Correct: []fixtures.Match{{Before: "east", Key: "grid"}}}
	e := &comparison.Evidence{Size: []int{644, 278}, Insets: []int{108, 30, 0, 0}, Fixed: &comparison.FixedCoverage{
		Included: true, Area: comparison.Area{Coverage: new(1.0)}, Corners: comparison.Area{Total: 3240, Covered: 3240, Coverage: new(1.0)}}}
	row := &comparison.Row{Key: "grid", Changed: new(1), Boxes: [][4]int{{332, 221, 1, 1}}, Sides: map[string]*comparison.Evidence{"before": e, "after": e}}
	r := &comparison.Result{Status: "complete", ComparisonStatus: "review", Regions: []*comparison.Row{row}, SingleCounts: map[string]int{"added": 1, "removed": 1, "ambiguous": 4}}
	if !ordersAccepted(r, score) {
		t.Fatal("expected review rejected")
	}
	reject := func() {
		t.Helper()
		if ordersAccepted(r, score) {
			t.Fatal("invalid benchmark passed")
		}
	}
	score.Passed = false
	reject()
	score.Passed = true
	score.Dialog = true
	reject()
	r.SingleCounts = map[string]int{"added": 0, "removed": 0, "ambiguous": 0}
	r.ComparisonStatus = "complete"
	if !ordersAccepted(r, score) {
		t.Fatal("complete dialog rejected")
	}
	r.Status = "partial"
	reject()
	r.Status = "complete"
	row.Changed = new(0)
	reject()
	row.Changed = new(1)
	for _, boxes := range [][][4]int{nil, {{332, 128, 45, 20}}, {{150, 221, 1, 1}}, {{332, 221, 1, 1}, {332, 128, 1, 1}}} {
		row.Boxes = boxes
		reject()
	}
	row.Boxes = [][4]int{{332, 221, 1, 1}}
	e.Fixed.Corners.Covered--
	reject()
	e.Fixed.Corners.Covered++
	e.Size[0]--
	reject()
	e.Size[0]++
	e.Fixed.Coverage = new(0.9)
	reject()
	e.Fixed.Coverage = new(1.0)
	delete(row.Sides, "after")
	reject()
}

func TestLocalDemoCLI(t *testing.T) {
	if os.Getenv("UI_COMPARE_EDGE") != "1" {
		t.Skip("set UI_COMPARE_EDGE=1 to use a temporary Edge profile")
	}
	for _, tc := range []struct {
		name string
		args []string
		code int
	}{
		{"configured", []string{"browser-demo"}, 0},
		{"auto", []string{"browser-demo", "--auto"}, 0},
		{"match", []string{"complex-demo", "--match-only", "--login"}, 0},
		{"orders", []string{"complex-demo", "--ignore-time", "seconds"}, 0},
		{"dialog", []string{"complex-demo", "--dialog", "--login"}, 0},
		{"no-diff", []string{"complex-demo", "--dialog", "--threshold", "255"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := tc.args
			if os.Getenv("UI_COMPARE_EDGE_VISIBLE") != "1" {
				args = append(args, "--headless")
			}
			dir := demoCommand(t, t.Context(), tc.code, args...)
			if tc.name != "configured" {
				demoFile(t, dir, "discovery.json", nil)
				demoFile(t, dir, "scene.auto.local.json", nil)
			} else if _, err := os.Stat(filepath.Join(dir, "discovery.json")); !os.IsNotExist(err) {
				t.Fatal("configured demo used discovery")
			}
			if slices.Contains(tc.args, "--login") {
				var login struct {
					Passed bool
					Steps  map[string][]string
				}
				demoFile(t, dir, "login.json", &login)
				if !login.Passed || !slices.Equal(login.Steps["before"], []string{"login", "home", "orders"}) || !slices.Equal(login.Steps["after"], []string{"login", "orders"}) {
					t.Fatal("wrong login stages")
				}
			}
			var score fixtures.Score
			if tc.args[0] == "complex-demo" {
				demoFile(t, dir, "matching.html", nil)
				demoFile(t, dir, "matching.json", &score)
				expected, pending := 7, 3
				if slices.Contains(tc.args, "--dialog") {
					expected, pending = 2, 0
					checkInventory(t, dir, true, [2]int{4, 3}, [2]int{5, 4})
				} else {
					checkInventory(t, dir, false, [2]int{7, 3}, [2]int{9, 4})
				}
				if !score.Passed || len(score.Correct) != expected || len(score.Pending["before"]) != pending || len(score.Pending["after"]) != pending {
					t.Fatal("wrong score")
				}
			}
			if tc.name == "match" {
				for _, name := range []string{"before", "after", "diff", "manifest.json", "report.html"} {
					if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
						t.Fatal("match-only produced comparison artifacts")
					}
				}
				return
			}
			var r comparison.Result
			demoFile(t, dir, "manifest.json", &r)
			for _, name := range []string{"report.html", "before/snapshot.json", "after/snapshot.json", "before/viewport.png", "after/viewport.png"} {
				demoFile(t, dir, name, nil)
			}
			if r.Status != "complete" || r.EvidenceBytes == 0 {
				t.Fatal(r.Status, r.Errors)
			}
			if tc.args[0] == "browser-demo" {
				key := "订单明细"
				if tc.name == "auto" {
					key = "Auto-R001"
				}
				if len(r.Regions) != 2 {
					t.Fatal("expected viewport and table")
				}
				for _, row := range r.Regions {
					if row.Key == "初始视口" {
						if row.Sides["before"].Excluded != 0 || row.Sides["after"].Excluded != 0 {
							t.Fatal("default masks must be disabled unless enabled")
						}
					} else if row.Key != key || row.Changed == nil || *row.Changed != 800 || !slices.Equal(row.Boxes, [][4]int{{140, 610, 40, 20}}) || !slices.Equal(row.Sides["before"].Size, []int{2440, 1900}) {
						t.Fatal("wrong nested grid")
					}
				}
				return
			}
			n := 10
			if score.Dialog {
				n = 2
				if len(r.Regions) != 3 || r.ComparisonStatus != "complete" {
					t.Fatal("unexpected background evidence")
				}
			} else if r.ComparisonStatus != "review" || r.IgnoreTime != "seconds" {
				t.Fatal("expected six single-sided regions and time filtering")
			}
			for _, side := range []string{"before", "after"} {
				if r.ScrollCoverage[side] != (comparison.ProgressCount{Full: n, Planned: n}) {
					t.Fatal("incomplete scroll evidence")
				}
			}
			checkEastEvidence(t, &r, score, tc.name == "no-diff")
		})
	}
}

func checkEastEvidence(t *testing.T, r *comparison.Result, score fixtures.Score, noDiff bool) {
	t.Helper()
	var key string
	for _, p := range score.Correct {
		if p.Before == "east" && p.After == "east" {
			key = p.Key
		}
	}
	for _, row := range r.Regions {
		if key == "" || row.Key != key {
			continue
		}
		for _, side := range []string{"before", "after"} {
			e := row.Sides[side]
			if e == nil || !slices.Equal(e.Size, []int{644, 278}) || !slices.Equal(e.Insets, []int{108, 30, 0, 0}) || e.Fixed == nil || !e.Fixed.Included || e.Fixed.Coverage == nil || *e.Fixed.Coverage != 1 || e.Fixed.Corners.Total != 3240 || e.Fixed.Corners.Covered != 3240 {
				t.Fatalf("incomplete %s east grid: %+v", side, e)
			}
		}
		if noDiff {
			if r.Threshold != 255 || r.Verdict != "no_change" || row.Changed == nil || *row.Changed != 0 || len(row.Boxes) != 0 {
				t.Fatal("unexpected high-threshold result")
			}
			return
		}
		if r.Verdict != "changed" || row.Changed == nil || *row.Changed <= 0 || len(row.Boxes) == 0 {
			t.Fatal("missing east changes")
		}
		for _, b := range row.Boxes {
			if b[0] < 322 || b[1] < 216 || b[0]+b[2] > 430 || b[1]+b[3] > 247 {
				t.Fatalf("change outside row 7 status cell: %v", b)
			}
		}
		return
	}
	t.Fatal("missing east evidence")
}

func TestDemoStopProtectsEvidence(t *testing.T) {
	root := t.TempDir()
	evidence := filepath.Join(root, "UICompare-existing")
	if err := os.Mkdir(evidence, 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"manifest.json", "matching.json", "before.html"} {
		if err := os.WriteFile(filepath.Join(evidence, file), []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if recordDemoStop(evidence, "failed") == nil {
		t.Fatal("existing manifest replaced")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, mode := range []string{"--match-only", "--preview"} {
		var out bytes.Buffer
		if code := runCLI(ctx, []string{"complex-demo", mode, "--output", root}, &out); code != 130 {
			t.Fatal("unexpected cancellation code", code)
		}
	}
	dirs, err := os.ReadDir(root)
	if err != nil || len(dirs) != 3 {
		t.Fatal("expected two new runs and original evidence", err)
	}
	for _, d := range dirs {
		dir := filepath.Join(root, d.Name())
		if dir == evidence {
			for _, file := range []string{"manifest.json", "matching.json", "before.html"} {
				if b, err := os.ReadFile(filepath.Join(dir, file)); err != nil || string(b) != "original" {
					t.Fatal("existing evidence changed", file, err)
				}
			}
			continue
		}
		var r comparison.Result
		demoFile(t, dir, "manifest.json", &r)
		if r.Run != d.Name() || r.Status != "cancelled" || r.ComparisonStatus != "cancelled" || r.Verdict != "unknown" {
			t.Fatal("wrong terminal state")
		}
	}
}
