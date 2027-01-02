package comparison

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type testAttempt struct {
	Number    int       `json:"number"`
	Before    testShape `json:"before"`
	After     testShape `json:"after"`
	Tiles     int       `json:"tiles"`
	Covered   int       `json:"coveredPixels"`
	Conflicts int       `json:"conflicts"`
	Reason    string    `json:"reason"`
}

type testShape struct {
	Size   [2]int     `json:"size"`
	Bounds [4]int     `json:"bounds"`
	Window [2]int     `json:"window"`
	Clip   [4]int     `json:"clip"`
	Gutter [2]float64 `json:"gutter"`
}

func shapeOf(w, h, sw, sh int) testShape {
	return testShape{Size: [2]int{sw, sh}, Bounds: [4]int{0, 0, sw, sh}, Window: [2]int{w, h}, Clip: [4]int{0, 0, w, h}, Gutter: [2]float64{0, 0}}
}

// TestReportCaptureSummary verifies the per-round summary and selected round
// survive replay and are shown in the offline report.
func TestReportCaptureSummary(t *testing.T) {
	attempts, err := json.Marshal([]testAttempt{
		{Number: 1, Before: shapeOf(800, 500, 2400, 1800), After: shapeOf(800, 500, 2400, 1801), Tiles: 8, Covered: 3900000, Reason: "滚动期间内容尺寸或容器边界变化"},
		{Number: 2, Before: shapeOf(800, 500, 2400, 1800), After: shapeOf(800, 500, 2400, 1800), Tiles: 8, Covered: 4320000, Reason: "完成"},
	})
	must(t, err)
	dir := fixture(t, func(folder string, s *snapshot, e *region) {
		must(t, savePNG(filepath.Join(folder, "tile.png"), solid(2400, 1800, white)))
		e.Size = []int{2400, 1800}
		e.Attempts = attempts
		e.Selected = 2
	})
	r := run(t, Options{Mode: "replay", Source: dir})
	row := r.Regions[0]
	if row.Sides["before"].Selected != 2 || row.Sides["after"].Selected != 2 {
		t.Fatalf("selected round lost on replay: %+v", row)
	}
	html := read(t, filepath.Join(r.Dir, "report.html"))
	for _, text := range []string{
		"采集诊断 · 重试 1 次 · 采用第 2 轮",
		"滚动期间内容尺寸或容器边界变化 · 8 块 · 冲突 0 px",
		"完成 · 8 块 · 冲突 0 px",
		"可视 800×500，内容 2400×1800，原点 (0, 0)，滚动条占位 0/0 px",
	} {
		if !strings.Contains(html, text) {
			t.Fatalf("missing %q in report:\n%s", text, html)
		}
	}
	// A single clean attempt produces no retry summary.
	clean := fixture(t, func(folder string, s *snapshot, e *region) {
		must(t, savePNG(filepath.Join(folder, "tile.png"), solid(4, 3, white)))
		e.Attempts = json.RawMessage(`[{"number":1,"reason":"完成"}]`)
		e.Selected = 1
	})
	cleanHTML := read(t, filepath.Join(run(t, Options{Mode: "replay", Source: clean}).Dir, "report.html"))
	if strings.Contains(cleanHTML, "采集诊断") {
		t.Fatal("clean round should not show a retry summary")
	}
}

// TestReportSingleAnchorAndPrecheck verifies the single-side jump anchor and
// that a selection history with warnings opens by default.
func TestReportSingleAnchorAndPrecheck(t *testing.T) {
	dir := fixture(t, func(folder string, s *snapshot, e *region) {
		e.Single = &Single{ID: "R001", Side: s.Side, Category: "ambiguous"}
		key := "Single-" + s.Side + "-R001"
		s.Regions = map[string]*region{key: e}
		s.Planned = []string{key}
		must(t, savePNG(filepath.Join(folder, "tile.png"), solid(4, 3, white)))
	})
	must(t, saveJSON(filepath.Join(dir, "precheck.json"), map[string]any{"decision": "continueWithWarnings", "repickCount": 1, "checks": []any{}}))
	r := run(t, Options{Mode: "replay", Source: dir})
	html := read(t, filepath.Join(r.Dir, "report.html"))
	for _, text := range []string{`href="#single"`, `id="single"`, "单侧截图 · 待复核", `<details open>`} {
		if !strings.Contains(html, text) {
			t.Fatalf("missing %q in report:\n%s", text, html)
		}
	}

	// Confirmed without warnings keeps the history closed.
	dir2 := fixture(t, func(folder string, s *snapshot, e *region) {
		e.Single = &Single{ID: "R001", Side: s.Side, Category: "ambiguous"}
		key := "Single-" + s.Side + "-R001"
		s.Regions = map[string]*region{key: e}
		s.Planned = []string{key}
		must(t, savePNG(filepath.Join(folder, "tile.png"), solid(4, 3, white)))
	})
	must(t, saveJSON(filepath.Join(dir2, "precheck.json"), map[string]any{"decision": "confirm", "repickCount": 0, "checks": []any{}}))
	html2 := read(t, filepath.Join(run(t, Options{Mode: "replay", Source: dir2}).Dir, "report.html"))
	if strings.Contains(html2, "<details open>") {
		t.Fatal("confirmed history should stay closed")
	}
}

// TestReportArtifactLinks verifies that pairings.json and matching.html links
// are emitted only when the files actually exist in the task directory.
func TestReportArtifactLinks(t *testing.T) {
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "matching.html"), []byte("<html>matching</html>"), 0600))
	must(t, saveJSON(filepath.Join(dir, "pairings.json"), map[string]any{"pairs": map[string]string{}}))
	r := &Result{Dir: dir, Scenario: "case", Threshold: 12, Verdict: "no_change", Status: "complete",
		Engine: "Go", Errors: []string{}, Regions: []*Row{}, ScrollCoverage: map[string]ProgressCount{},
		ManualPairs: map[string]string{}, SingleCounts: map[string]int{"added": 0, "removed": 0, "ambiguous": 0},
		Inventory: map[string][]any{}, SkippedFrames: map[string][]SkippedFrame{}, ValueMasks: map[string]*MaskStats{}}
	must(t, render(context.Background(), r))
	html := read(t, filepath.Join(dir, "report.html"))
	for _, text := range []string{`href="pairings.json"`, `href="matching.html"`, "查看人工配对记录", "查看自动配对验收与预期待确认项"} {
		if !strings.Contains(html, text) {
			t.Fatalf("missing %q in report:\n%s", text, html)
		}
	}

	dir2 := t.TempDir()
	r2 := &Result{Dir: dir2, Scenario: "case", Threshold: 12, Verdict: "no_change", Status: "complete",
		Engine: "Go", Errors: []string{}, Regions: []*Row{}, ScrollCoverage: map[string]ProgressCount{},
		ManualPairs: map[string]string{}, SingleCounts: map[string]int{"added": 0, "removed": 0, "ambiguous": 0},
		Inventory: map[string][]any{}, SkippedFrames: map[string][]SkippedFrame{}, ValueMasks: map[string]*MaskStats{}}
	must(t, render(context.Background(), r2))
	html2 := read(t, filepath.Join(dir2, "report.html"))
	if strings.Contains(html2, "pairings.json") || strings.Contains(html2, "matching.html") {
		t.Fatal("artifact links should be absent without the files")
	}
}
