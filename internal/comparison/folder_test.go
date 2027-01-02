package comparison

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNamedRunIsolation(t *testing.T) {
	base := t.TempDir()
	o := Options{Output: base, Folder: &RunFolder{}}
	for _, name := range []string{"", " ", ".", "..", "../outside", "a/b", `a\b`, "C:temp", "a.", "a ", "a*", "a?", "a|", "a<", "a>", "a\"", "a\x00", "a\n", "a\x1f", "CON.txt", "prn .png", "Aux", "NUL", "conin$", "ConOut$.abc", "com9", "lpt¹.txt", "COM²", "LPT³"} {
		o.Folder.Name = name
		if _, err := newRun(o); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	if entries, err := os.ReadDir(base); err != nil || len(entries) != 0 {
		t.Fatal("invalid names created output")
	}
	o.Folder.Name = "订单 01"
	results := make(chan error, 2)
	for range 2 {
		go func() {
			out, err := newRun(o)
			if err == nil {
				out.root.Close()
			}
			results <- err
		}()
	}
	first, second := <-results, <-results
	if (first == nil) == (second == nil) {
		t.Fatal("concurrent names were not exclusive")
	}
	existing := filepath.Join(base, o.Folder.Name, "report.html")
	must(t, os.WriteFile(existing, []byte("original"), 0600))
	if _, err := newRun(o); err == nil || !strings.Contains(err.Error(), "同名") {
		t.Fatal("reused directory")
	}
	if b, err := os.ReadFile(existing); err != nil || string(b) != "original" {
		t.Fatal("overwrote report")
	}
	o.Folder.Name = "file"
	must(t, os.WriteFile(filepath.Join(base, "file"), []byte("original"), 0600))
	if _, err := newRun(o); err == nil {
		t.Fatal("reused file")
	}
	o.Folder.Name = "alias"
	if os.Symlink(t.TempDir(), filepath.Join(base, "alias")) == nil {
		if _, err := newRun(o); err == nil {
			t.Fatal("followed existing link")
		}
	}
}

func TestNamedRunSourceAndCancellation(t *testing.T) {
	base := t.TempDir()
	source := filepath.Join(base, "source")
	must(t, os.Mkdir(source, 0700))
	o := Options{Mode: "replay", Source: source, Output: filepath.Join(source, "nested"), Folder: &RunFolder{Name: "copy", CreateParent: true}}
	if _, err := newRun(o); err == nil || !strings.Contains(err.Error(), "原任务目录之外") {
		t.Fatal("wrote inside source")
	}
	if entries, err := os.ReadDir(source); err != nil || len(entries) != 0 {
		t.Fatal("changed original")
	}
	o.Folder.CreateParent = false
	o.Output = filepath.Join(base, "missing")
	o.Mode = "capture"
	if _, err := newRun(o); err == nil {
		t.Fatal("recreated custom parent")
	}
	o.Output = base
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, err := RunCaptureTo(ctx, o, nil, func(ctx context.Context, dir string, update func(string, int) error) error {
		cancel()
		return update("sample", 10)
	})
	if err == nil || r == nil || r.Status != "cancelled" || r.Verdict != "unknown" || r.Run != "copy" {
		t.Fatal("lost cancelled task")
	}
	if _, err := os.Stat(filepath.Join(base, "copy", "progress.json")); err != nil {
		t.Fatal("missing cancellation record")
	}
	if _, err := newRun(o); err == nil {
		t.Fatal("reused cancelled directory")
	}
	if _, err := os.Stat(filepath.Join(base, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("missing parent recreated")
	}
}
