package edge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"ui-compare/internal/comparison"
)

func readBytes(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestCaptureDiagnosticsSummary(t *testing.T) {
	snap := &comparison.CaptureSnapshot{
		Side:   "before",
		Errors: []string{"grid 采集失败，请检查锚点、可见性和容器变换"},
		Regions: map[string]*comparison.CaptureRegion{
			"drift": {Attempts: json.RawMessage(`[{"reason":"滚动期间内容尺寸或容器边界变化"},{"reason":"完成"}]`), Selected: 2},
			"clean": {Attempts: json.RawMessage(`[{"reason":"完成"}]`), Selected: 1},
			"empty": {},
		},
	}
	diag := captureDiagnostics(snap)
	if len(diag) != 1 {
		t.Fatalf("unexpected diagnostics %#v", diag)
	}
	item, ok := diag["drift"].(map[string]any)
	if !ok || item["selectedAttempt"] != 2 {
		t.Fatalf("missing drift summary %#v", diag)
	}
	var attempts []struct {
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(item["attempts"].(json.RawMessage), &attempts); err != nil || len(attempts) != 2 || attempts[0].Reason != "滚动期间内容尺寸或容器边界变化" {
		t.Fatalf("unexpected attempts %#v", item)
	}
}

func TestSaveAbortRecords(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "before"), 0700); err != nil {
		t.Fatal(err)
	}
	snap := &comparison.CaptureSnapshot{
		Side:   "before",
		Errors: []string{"grid 采集失败，请检查锚点、可见性和容器变换"},
		Regions: map[string]*comparison.CaptureRegion{
			"drift": {Attempts: json.RawMessage(`[{"reason":"拼接冲突"},{"reason":"完成"}]`), Selected: 2},
		},
	}
	c := &collection{}
	c.saveAbortRecords(dir, snap)

	var errors []string
	if err := json.Unmarshal(readBytes(t, filepath.Join(dir, "before", "errors.json")), &errors); err != nil || len(errors) != 1 || errors[0] != "grid 采集失败，请检查锚点、可见性和容器变换" {
		t.Fatalf("unexpected errors.json %v %v", errors, err)
	}
	var diag map[string]any
	if err := json.Unmarshal(readBytes(t, filepath.Join(dir, "before", "capture-diagnostics.json")), &diag); err != nil || diag["drift"] == nil {
		t.Fatalf("unexpected capture-diagnostics.json %v %v", diag, err)
	}

	// A clean abort with no errors or retries writes nothing.
	dir2 := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir2, "before"), 0700); err != nil {
		t.Fatal(err)
	}
	clean := &comparison.CaptureSnapshot{Side: "before", Errors: []string{}, Regions: map[string]*comparison.CaptureRegion{}}
	c.saveAbortRecords(dir2, clean)
	if _, err := os.Stat(filepath.Join(dir2, "before", "errors.json")); !os.IsNotExist(err) {
		t.Fatal("unexpected errors.json for clean abort")
	}
	if _, err := os.Stat(filepath.Join(dir2, "before", "capture-diagnostics.json")); !os.IsNotExist(err) {
		t.Fatal("unexpected capture-diagnostics.json for clean abort")
	}
}
