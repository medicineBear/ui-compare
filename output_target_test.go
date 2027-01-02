package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"ui-compare/internal/comparison"
	"ui-compare/internal/edge"
)

func targetPairingPost(t *testing.T, d *desktop, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest("POST", "/api/pairing"+path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	answer := httptest.NewRecorder()
	d.assets().ServeHTTP(answer, request)
	return answer
}

func targetPairingRun(t *testing.T, d *desktop, parent, name string, autoOpen bool) {
	t.Helper()
	o := d.pairing.offline
	if err := o.setOutput(parent); err != nil {
		t.Fatal(err)
	}
	catalog, err := comparison.OpenPairSource(desktopPairSource(t))
	if err != nil {
		t.Fatal(err)
	}
	d.pairing.catalog = catalog
	d.pairing.pairs = map[string]string{"R001": "R002"}
	body, err := json.Marshal(map[string]any{"runName": name, "autoOpen": autoOpen})
	if err != nil {
		t.Fatal(err)
	}
	answer := targetPairingPost(t, d, "/run", string(body))
	if answer.Code != 200 {
		t.Fatalf("pairing run: %d %s", answer.Code, answer.Body.String())
	}
	<-o.done
	if o.state.Result == nil || o.state.Error != "" {
		t.Fatalf("pairing failed: %v %s", o.state.Result, o.state.Error)
	}
}

func targetPreview(t *testing.T, live *liveTasks, name string) (*edge.Preview, *comparison.RunFolder) {
	t.Helper()
	folder, err := live.runFolder(name)
	if err != nil {
		t.Fatal(err)
	}
	preview := &edge.Preview{Revision: 7}
	live.preview = preview
	live.seen = map[string]bool{"before": true, "after": true}
	live.opts = edge.CaptureOptions{Scope: "manual", Output: live.state.Paths["output"], Folder: folder}
	return preview, folder
}

func targetConfirm(t *testing.T, d *desktop, revision uint64) *httptest.ResponseRecorder {
	t.Helper()
	body := `{"revision":` + strconv.FormatUint(revision, 10) + `}`
	request := httptest.NewRequest("POST", "/api/capture/confirm", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	answer := httptest.NewRecorder()
	d.assets().ServeHTTP(answer, request)
	if answer.Code == 200 {
		<-d.live.done
	}
	return answer
}

func TestReportPreviewDefaultRootChange(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "prefs")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	d := newDesktopAt(root)
	defer d.shutdown()
	o := d.live.offline
	targetPreview(t, d.live, "review")
	alternate := t.TempDir()
	if err := os.Rename(root, filepath.Join(base, "backup")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(alternate, root); err != nil {
		t.Fatal(err)
	}
	if _, err := o.runFolder("review"); err == nil || !strings.Contains(err.Error(), "保存位置") {
		t.Fatal("new preflight accepted replaced root", err)
	}
	answer := targetConfirm(t, d, 7)
	if answer.Code != 409 || !strings.Contains(answer.Body.String(), "重新") {
		t.Fatalf("confirm accepted replaced root: %d %s", answer.Code, answer.Body.String())
	}
	if _, err := os.Stat(filepath.Join(alternate, "Reports")); !os.IsNotExist(err) {
		t.Fatal("previously approved default wrote to alternate root through link")
	}
}

func TestReportPreviewRootReplacedByDirectory(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "prefs")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	d := newDesktopAt(root)
	defer d.shutdown()
	o := d.live.offline
	targetPreview(t, d.live, "review")
	if err := os.Rename(root, filepath.Join(base, "backup")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "Reports"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := o.runFolder("review"); err == nil {
		t.Fatal("accepted recreated root directory")
	}
	answer := targetConfirm(t, d, 7)
	if answer.Code != 409 {
		t.Fatalf("confirm accepted recreated root: %d %s", answer.Code, answer.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "Reports", "review")); !os.IsNotExist(err) {
		t.Fatal("wrote to recreated root directory")
	}
}

func TestReportPreviewSelectedParentChange(t *testing.T) {
	base := t.TempDir()
	parent := filepath.Join(base, "selected")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	d := newDesktopAt(t.TempDir())
	defer d.shutdown()
	o := d.live.offline
	if err := o.setOutput(parent); err != nil {
		t.Fatal(err)
	}
	targetPreview(t, d.live, "review")
	alternate := t.TempDir()
	if err := os.Rename(parent, filepath.Join(base, "previous")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(alternate, parent); err != nil {
		t.Fatal(err)
	}
	if _, err := o.runFolder("review"); err == nil {
		t.Fatal("accepted replaced selected parent")
	}
	answer := targetConfirm(t, d, 7)
	if answer.Code != 409 {
		t.Fatalf("confirm accepted replaced selected parent: %d %s", answer.Code, answer.Body.String())
	}
	if _, err := os.Stat(filepath.Join(alternate, "review")); !os.IsNotExist(err) {
		t.Fatal("wrote to alternate selected parent")
	}
}

func TestReportCreateRevalidatesTarget(t *testing.T) {
	t.Run("default root", func(t *testing.T) {
		base := t.TempDir()
		root := filepath.Join(base, "prefs")
		if err := os.Mkdir(root, 0700); err != nil {
			t.Fatal(err)
		}
		d := newDesktopAt(root)
		defer d.shutdown()
		o := d.pairing.offline
		folder, err := o.runFolder("review")
		if err != nil {
			t.Fatal(err)
		}
		parent := o.state.Paths["output"]
		alternate := t.TempDir()
		if err := os.Rename(root, filepath.Join(base, "backup")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(alternate, root); err != nil {
			t.Fatal(err)
		}
		result, err := comparison.RunCaptureTo(t.Context(), comparison.Options{Output: parent, Folder: folder, Threshold: 12}, nil,
			func(ctx context.Context, _ string, update func(string, int) error) error {
				return update("准备对比任务", 5)
			})
		if err == nil || result != nil || !strings.Contains(err.Error(), "保存位置") {
			t.Fatalf("creation accepted replaced root: %v %v", result, err)
		}
		if _, err := os.Stat(filepath.Join(alternate, "Reports")); !os.IsNotExist(err) {
			t.Fatal("creation wrote through replaced root")
		}
	})
	t.Run("selected parent", func(t *testing.T) {
		base := t.TempDir()
		parent := filepath.Join(base, "selected")
		if err := os.Mkdir(parent, 0700); err != nil {
			t.Fatal(err)
		}
		d := newDesktopAt(t.TempDir())
		defer d.shutdown()
		o := d.pairing.offline
		if err := o.setOutput(parent); err != nil {
			t.Fatal(err)
		}
		folder, err := o.runFolder("review")
		if err != nil {
			t.Fatal(err)
		}
		alternate := t.TempDir()
		if err := os.Rename(parent, filepath.Join(base, "previous")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(alternate, parent); err != nil {
			t.Fatal(err)
		}
		result, err := comparison.RunCaptureTo(t.Context(), comparison.Options{Output: parent, Folder: folder, Threshold: 12}, nil,
			func(ctx context.Context, _ string, update func(string, int) error) error {
				return update("准备对比任务", 5)
			})
		if err == nil || result != nil {
			t.Fatalf("creation accepted replaced parent: %v %v", result, err)
		}
		if _, err := os.Stat(filepath.Join(alternate, "review")); !os.IsNotExist(err) {
			t.Fatal("creation wrote through replaced parent")
		}
	})
}

func TestReportRunStopsWhenTargetChanges(t *testing.T) {
	run := func(t *testing.T, replace func(outer, parent, task string) (string, error)) {
		t.Helper()
		outer := t.TempDir()
		parent := filepath.Join(outer, "selected")
		if err := os.Mkdir(parent, 0700); err != nil {
			t.Fatal(err)
		}
		d := newDesktopAt(t.TempDir())
		defer d.shutdown()
		o := d.pairing.offline
		if err := o.setOutput(parent); err != nil {
			t.Fatal(err)
		}
		folder, err := o.runFolder("review")
		if err != nil {
			t.Fatal(err)
		}
		var writeErr error
		var moved string
		result, err := comparison.RunCaptureTo(t.Context(), comparison.Options{Output: parent, Folder: folder, Threshold: 12}, nil,
			func(ctx context.Context, dir string, update func(string, int) error) error {
				if err := update("准备对比任务", 5); err != nil {
					return err
				}
				if moved, err = replace(outer, parent, dir); err != nil {
					return err
				}
				im := image.NewRGBA(image.Rect(0, 0, 2, 2))
				writeErr = comparison.SaveTileContext(ctx, filepath.Join(dir, "before"), "tile.png", im)
				return writeErr
			})
		if err == nil || result != nil || writeErr == nil || !strings.Contains(writeErr.Error(), "保存位置") {
			t.Fatalf("run did not stop after target change: result=%v err=%v write=%v", result, err, writeErr)
		}
		if _, err := os.Stat(filepath.Join(outer, "alternate", "review")); !os.IsNotExist(err) {
			t.Fatal("created alternate target")
		}
		if _, err := os.Stat(filepath.Join(parent, "review", "before", "tile.png")); !os.IsNotExist(err) {
			t.Fatal("wrote through changed parent")
		}
		if _, err := os.Stat(filepath.Join(moved, "before", "tile.png")); !os.IsNotExist(err) {
			t.Fatal("wrote tile after target changed")
		}
		if _, err := os.Stat(filepath.Join(moved, "report.html")); !os.IsNotExist(err) {
			t.Fatal("generated report after target changed")
		}
	}
	t.Run("parent replaced by link", func(t *testing.T) {
		run(t, func(outer, parent, _ string) (string, error) {
			alternate := filepath.Join(outer, "alternate")
			if err := os.Mkdir(alternate, 0700); err != nil {
				return "", err
			}
			previous := filepath.Join(outer, "previous")
			if err := os.Rename(parent, previous); err != nil {
				return "", err
			}
			if err := os.Symlink(alternate, parent); err != nil {
				return "", err
			}
			return filepath.Join(previous, "review"), nil
		})
	})
	t.Run("task directory replaced", func(t *testing.T) {
		run(t, func(_, parent, task string) (string, error) {
			previous := filepath.Join(parent, "previous")
			if err := os.Rename(task, previous); err != nil {
				return "", err
			}
			if err := os.Mkdir(task, 0700); err != nil {
				return "", err
			}
			return previous, nil
		})
	})
}

func TestReportOpenParentChange(t *testing.T) {
	outer := t.TempDir()
	parent := filepath.Join(outer, "selected")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	d := newDesktopAt(t.TempDir())
	defer d.shutdown()
	o := d.pairing.offline
	opened := ""
	o.open = func(path string) error { opened = path; return nil }
	targetPairingRun(t, d, parent, "review", false)
	original := filepath.Join(parent, "review", "report.html")
	answer := targetPairingPost(t, d, "/open", "{}")
	if answer.Code != 200 || opened != original {
		t.Fatalf("normal open failed: %d %q", answer.Code, opened)
	}
	opened = ""
	alternate := t.TempDir()
	if err := os.Mkdir(filepath.Join(alternate, "review"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(alternate, "review", "report.html"), []byte("different"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(parent, filepath.Join(outer, "previous")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(alternate, parent); err != nil {
		t.Fatal(err)
	}
	if err := o.openFolder(); err == nil {
		t.Fatal("opened linked parent")
	}
	answer = targetPairingPost(t, d, "/open", "{}")
	if answer.Code == 200 || !strings.Contains(answer.Body.String(), "重新") || opened != "" {
		t.Fatalf("opened alternate report: %d %q %s", answer.Code, opened, answer.Body.String())
	}
}

func TestReportOpenTargetChanged(t *testing.T) {
	t.Run("in place report rewrite", func(t *testing.T) {
		parent := t.TempDir()
		d := newDesktopAt(t.TempDir())
		defer d.shutdown()
		o := d.pairing.offline
		opened := ""
		o.open = func(path string) error { opened = path; return nil }
		targetPairingRun(t, d, parent, "review", false)
		report := filepath.Join(parent, "review", "report.html")
		data, err := os.ReadFile(report)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(report, bytes.Repeat([]byte("x"), len(data)), 0600); err != nil {
			t.Fatal(err)
		}
		answer := targetPairingPost(t, d, "/open", "{}")
		if answer.Code == 200 || opened != "" || !strings.Contains(answer.Body.String(), "重新") {
			t.Fatalf("opened rewritten report: %d %q %s", answer.Code, opened, answer.Body.String())
		}
	})
	t.Run("same name task directory", func(t *testing.T) {
		outer := t.TempDir()
		parent := filepath.Join(outer, "selected")
		if err := os.Mkdir(parent, 0700); err != nil {
			t.Fatal(err)
		}
		d := newDesktopAt(t.TempDir())
		defer d.shutdown()
		o := d.pairing.offline
		opened := ""
		o.open = func(path string) error { opened = path; return nil }
		targetPairingRun(t, d, parent, "review", false)
		report := filepath.Join(parent, "review", "report.html")
		data, err := os.ReadFile(report)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(parent, "review"), filepath.Join(parent, "previous")); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(parent, "review"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(report, data, 0600); err != nil {
			t.Fatal(err)
		}
		answer := targetPairingPost(t, d, "/open", "{}")
		if answer.Code == 200 || opened != "" {
			t.Fatalf("opened report from replaced task directory: %d %q", answer.Code, opened)
		}
	})
	t.Run("preference switched after result", func(t *testing.T) {
		outer := t.TempDir()
		parent := filepath.Join(outer, "selected")
		if err := os.Mkdir(parent, 0700); err != nil {
			t.Fatal(err)
		}
		d := newDesktopAt(t.TempDir())
		defer d.shutdown()
		o := d.pairing.offline
		opened := ""
		o.open = func(path string) error { opened = path; return nil }
		targetPairingRun(t, d, parent, "review", false)
		original := filepath.Join(parent, "review", "report.html")
		next := t.TempDir()
		if err := d.live.setOutput(next); err != nil {
			t.Fatal(err)
		}
		answer := targetPairingPost(t, d, "/open", "{}")
		if answer.Code != 200 || opened != original {
			t.Fatalf("old result did not use original parent: %d %q %s", answer.Code, opened, answer.Body.String())
		}
		opened = ""
		if err := os.Rename(parent, filepath.Join(outer, "previous")); err != nil {
			t.Fatal(err)
		}
		alternate := t.TempDir()
		if err := os.Mkdir(filepath.Join(alternate, "review"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(alternate, "review", "report.html"), []byte("different"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(alternate, parent); err != nil {
			t.Fatal(err)
		}
		answer = targetPairingPost(t, d, "/open", "{}")
		if answer.Code == 200 || opened != "" {
			t.Fatalf("opened changed original parent after preference switch: %d %q", answer.Code, opened)
		}
	})
	t.Run("automatic open warns and stops", func(t *testing.T) {
		outer := t.TempDir()
		parent := filepath.Join(outer, "selected")
		if err := os.Mkdir(parent, 0700); err != nil {
			t.Fatal(err)
		}
		d := newDesktopAt(t.TempDir())
		defer d.shutdown()
		o := d.pairing.offline
		if err := o.setOutput(parent); err != nil {
			t.Fatal(err)
		}
		folder, err := o.runFolder("review")
		if err != nil {
			t.Fatal(err)
		}
		result, err := comparison.Run(t.Context(), comparison.Options{Mode: "replay", Source: desktopPairSource(t),
			Output: parent, Threshold: 18, Folder: folder, Pairs: map[string]string{"R001": "R002"}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		alternate := t.TempDir()
		if err := os.Mkdir(filepath.Join(alternate, "review"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(alternate, "review", "report.html"), []byte("different"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(parent, filepath.Join(outer, "previous")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(alternate, parent); err != nil {
			t.Fatal(err)
		}
		opened := ""
		o.open = func(path string) error { opened = path; return nil }
		o.autoOpen = true
		o.finishReport(result)
		if opened != "" || o.state.OpenWarning == "" || o.state.Result == nil || !strings.Contains(o.state.OpenWarning, "重新") {
			t.Fatalf("automatic open accepted replaced parent: %q %+v", opened, o.state)
		}
	})
}

func TestReportAliasAncestorPath(t *testing.T) {
	outer := t.TempDir()
	real := filepath.Join(outer, "real")
	if err := os.Mkdir(real, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(outer, "alias")
	if err := os.Symlink(real, alias); err != nil {
		t.Skip("system does not allow test links")
	}
	selected := filepath.Join(alias, "selected")
	if err := os.Mkdir(selected, 0700); err != nil {
		t.Fatal(err)
	}
	d := newDesktopAt(t.TempDir())
	defer d.shutdown()
	o := d.pairing.offline
	opened := ""
	o.open = func(path string) error { opened = path; return nil }
	targetPairingRun(t, d, selected, "review", false)
	report := filepath.Join(selected, "review", "report.html")
	answer := targetPairingPost(t, d, "/open", "{}")
	if answer.Code != 200 || opened != report {
		t.Fatalf("alias path broken: %d %q %s", answer.Code, opened, answer.Body.String())
	}
	if _, err := os.Stat(filepath.Join(real, "selected", "review", "report.html")); err != nil {
		t.Fatal("report not written under real ancestor")
	}
}
