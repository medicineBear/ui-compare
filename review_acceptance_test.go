package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ui-compare/internal/comparison"
	"ui-compare/internal/edge"
)

// Independent acceptance regression for the save-directory and task-identity
// review (see docs/FEATURES.md §4.9, §8.2, §8.6, §9.8). Each case drives the
// real HTTP handlers, filesystem and task engine with an isolated temporary
// config root, a fake native picker/opener, and no Edge connection.

func reviewErr(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

// The save parent swapped for a link to a different same-named report must not
// be opened, for both the manual "报告目录" action and POST /api/pairing/open.
func TestReviewRedirectReport(t *testing.T) {
	base := t.TempDir()
	parent := filepath.Join(base, "selected")
	reviewErr(t, os.Mkdir(parent, 0700))
	d := newDesktopAt(t.TempDir())
	defer d.shutdown()
	o := d.pairing.offline
	reviewErr(t, o.setOutput(parent))
	f, err := o.runFolder("review")
	reviewErr(t, err)
	d.pairing.catalog, err = comparison.OpenPairSource(desktopPairSource(t))
	reviewErr(t, err)
	d.pairing.pairs = map[string]string{"R001": "R002"}
	request := httptest.NewRequest("POST", "/api/pairing/run", strings.NewReader(`{"runName":"review","autoOpen":false}`))
	request.Header.Set("Content-Type", "application/json")
	answer := httptest.NewRecorder()
	d.assets().ServeHTTP(answer, request)
	if answer.Code != 200 {
		t.Fatal(answer.Code)
	}
	<-o.done
	if o.state.Result == nil {
		t.Fatal(o.state.Error)
	}
	alternate := t.TempDir()
	reviewErr(t, os.Mkdir(filepath.Join(alternate, f.Name), 0700))
	reviewErr(t, os.WriteFile(filepath.Join(alternate, f.Name, "report.html"), []byte("different"), 0600))
	reviewErr(t, os.Rename(parent, filepath.Join(base, "previous")))
	reviewErr(t, os.Symlink(alternate, parent))
	o.open = func(p string) error {
		b, e := os.ReadFile(p)
		reviewErr(t, e)
		if string(b) == "different" {
			t.Error("opened the alternate report through replaced parent")
		}
		return nil
	}
	if err := o.openFolder(); err == nil {
		t.Fatal("opened linked parent")
	}

	r := httptest.NewRequest("POST", "/api/pairing/open", strings.NewReader("{}"))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	d.assets().ServeHTTP(w, r)
	if w.Code == 200 {
		t.Error("POST /api/pairing/open returned HTTP 200")
	}
}

// A default Reports preview must not write through a config root that was
// renamed and replaced by a link after the preview was shown.
func TestReviewPreviewRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "prefs")
	reviewErr(t, os.Mkdir(root, 0700))
	d := newDesktopAt(root)
	defer d.shutdown()
	o := d.live.offline
	f, err := o.runFolder("review")
	reviewErr(t, err)
	parent := o.state.Paths["output"]
	d.live.preview = &edge.Preview{Revision: 7}
	d.live.seen = map[string]bool{"before": true, "after": true}
	d.live.opts = edge.CaptureOptions{Scope: "manual", Output: parent, Folder: f}
	alternate := t.TempDir()
	reviewErr(t, os.Rename(root, filepath.Join(base, "backup")))
	reviewErr(t, os.Symlink(alternate, root))
	if _, err := o.runFolder("review"); err == nil {
		t.Fatal("new preflight did not reject link")
	}
	request := httptest.NewRequest("POST", "/api/capture/confirm", strings.NewReader(`{"revision":7}`))
	request.Header.Set("Content-Type", "application/json")
	answer := httptest.NewRecorder()
	d.assets().ServeHTTP(answer, request)
	switch answer.Code {
	case 200:
		<-d.live.done
	case 400, 409:
	default:
		t.Fatal(answer.Code)
	}
	if _, err := os.Stat(filepath.Join(alternate, "Reports", "review", "manifest.json")); err == nil {
		t.Error("previously approved default wrote to alternate root through link")
	}
}

func TestReviewRestart(t *testing.T) {
	root, chosen := t.TempDir(), t.TempDir()
	d := newDesktopAt(root)
	reviewErr(t, d.pairing.setOutput(chosen))
	if s := liveRequest(t, d.assets(), "", "", 200); s.Output != chosen {
		t.Error("shared location")
	}
	d.shutdown()
	d = newDesktopAt(root)
	defer d.shutdown()
	if d.pairing.state.Paths["output"] != chosen || d.live.state.Paths["output"] != chosen || d.offline.state.Paths["output"] != "" {
		t.Error("restart")
	}
	d.live.pick = func(string) (string, error) { return "", nil }
	liveRequest(t, d.assets(), "/output", "{}", 200)
	if newReportFolders(root).path != chosen {
		t.Error("cancel")
	}
}

func TestReviewConcurrent(t *testing.T) {
	out := t.TempDir()
	const count = 24
	results := make(chan error, count)
	var wg sync.WaitGroup
	for range count {
		wg.Go(func() {
			_, err := comparison.Run(t.Context(), comparison.Options{Output: out, Mode: "images", Before: "build/appicon.png", After: "build/appicon.png", Folder: &comparison.RunFolder{Name: "批次"}}, nil)
			results <- err
		})
	}
	wg.Wait()
	close(results)
	n := 0
	for err := range results {
		if err == nil {
			n++
		}
	}
	if n != 1 {
		t.Fatal(n)
	}
	if _, err := os.Stat(filepath.Join(out, "批次", "report.html")); err != nil {
		t.Fatal(err)
	}
}
