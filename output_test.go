package main

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"ui-compare/internal/comparison"
	"ui-compare/internal/edge"
)

func TestReportFolderPreference(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	old := filepath.Join(root, "旧目录, A")
	if err := os.Mkdir(old, 0700); err != nil {
		t.Fatal(err)
	}
	ini := filepath.Join(root, "desktop.ini")
	content := "[other]\nfolder=ignored\n[reports]\nfolder=" + strconv.Quote(old) + "\n"
	if err := os.WriteFile(ini, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	d := newDesktopAt(root)
	defer d.shutdown()
	h := d.assets()
	var opened string
	d.live.open = func(path string) error { opened = path; return nil }
	if s := liveRequest(t, h, "", "", 200); s.Output != old || s.OutputWarning != "" {
		t.Fatal("did not read old desktop preference")
	}
	if _, err := os.Stat(filepath.Join(root, outputFile)); !os.IsNotExist(err) {
		t.Fatal("reading a preference must not write it back")
	}
	d.live.pick = func(string) (string, error) { return other, nil }
	liveRequest(t, h, "/output", "{}", 200)
	d.live.pick = func(string) (string, error) { return "", nil }
	if s := liveRequest(t, h, "/output", "{}", 200); s.Output != other || s.OutputWarning != "" {
		t.Fatal("cancel changed selected directory")
	}
	liveRequest(t, h, "/folder", `{"path":"sensitive-value"}`, 400)
	liveRequest(t, h, "/folder", "{}", 200)
	if opened != other || newReportFolders(root).path != other {
		t.Fatal("explicit parent did not take priority")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/pairing", nil))
	var p pairingState
	if json.Unmarshal(w.Body.Bytes(), &p) != nil || p.Paths["output"] != other || d.offline.state.Paths["output"] != "" {
		t.Fatal("only pairing should reuse capture preference")
	}
	defaultDir := filepath.Join(root, "Reports")
	if s := liveRequest(t, h, "/default", "{}", 200); s.Output != defaultDir || newReportFolders(root).path != defaultDir {
		t.Fatal("reset did not persist")
	}
	if _, err := os.Stat(defaultDir); !os.IsNotExist(err) {
		t.Fatal("reset created directory before use")
	}
	liveRequest(t, h, "/folder", "{}", 200)
	if opened != defaultDir {
		t.Fatal("failed to create and open default directory")
	}
	if data, err := os.ReadFile(ini); err != nil || string(data) != content {
		t.Fatal("original preference was modified")
	}
}

func TestReportFolderFallback(t *testing.T) {
	root, chosen := t.TempDir(), t.TempDir()
	path := filepath.Join(root, outputFile)
	for _, corrupt := range []string{"{", `"../outside"`, `null`, strings.Repeat("x", maxPreference+1)} {
		if err := os.WriteFile(path, []byte(corrupt), 0600); err != nil {
			t.Fatal(err)
		}
		s := newReportFolders(root)
		if s.path != filepath.Join(root, "Reports") || s.warning == "" {
			t.Fatal("corrupt preference did not fall back visibly")
		}
	}
	d := newDesktopAt(root)
	defer d.shutdown()
	h := d.assets()
	d.live.pick = func(string) (string, error) { return chosen, nil }
	liveRequest(t, h, "/output", "{}", 200)
	if err := os.Remove(chosen); err != nil {
		t.Fatal(err)
	}
	reopened := newReportTask(newReportFolders(root))
	if _, err := reopened.runFolder("sample"); !errors.Is(err, errFolder) {
		t.Fatal("missing custom parent redirected or recreated")
	}
	liveRequest(t, h, "/folder", "{}", 400)
	if _, err := os.Stat(chosen); !os.IsNotExist(err) {
		t.Fatal("custom parent recreated")
	}
	d.live.pick = func(string) (string, error) { return path, nil }
	liveRequest(t, h, "/output", "{}", 400)
	if newReportFolders(root).path != chosen {
		t.Fatal("invalid selection replaced preference")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	next := t.TempDir()
	d.live.pick = func(string) (string, error) { return next, nil }
	if s := liveRequest(t, h, "/output", "{}", 200); s.Output != next || s.OutputWarning == "" || strings.Contains(s.OutputWarning, next) {
		t.Fatal("save failure lost explicit choice or exposed private data")
	}
}

func TestReportLegacyPathAndPreferenceLinks(t *testing.T) {
	win, err := legacyFolder([]byte("\ufeff[reports]\r\nfolder=D:\\\\UI测试\\\\2027 年\r\n"))
	if err != nil || win != `D:\UI测试\2027 年` {
		t.Fatal("lost Qt escaped separators")
	}
	root, target := t.TempDir(), t.TempDir()
	link := filepath.Join(root, outputFile)
	original := filepath.Join(target, "untouched")
	if err := os.WriteFile(original, []byte(strconv.Quote(target)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(original, link); err != nil {
		t.Skip("system does not allow test links")
	}
	o := newReportTask(newReportFolders(root))
	if o.state.Paths["output"] != filepath.Join(root, "Reports") || o.state.OutputWarning == "" {
		t.Fatal("read linked preference")
	}
	if err := o.setOutput(t.TempDir()); err != nil || o.state.OutputWarning == "" {
		t.Fatal("linked preference did not fall back to session")
	}
	if path, err := os.Readlink(link); err != nil || path != original {
		t.Fatal("replaced preference link")
	}
	if data, err := os.ReadFile(original); err != nil || string(data) != strconv.Quote(target) {
		t.Fatal("overwrote external file")
	}
}

func TestReportPreviewDestination(t *testing.T) {
	d := newDesktopAt(t.TempDir())
	defer d.shutdown()
	h := d.assets()
	first, second := t.TempDir(), t.TempDir()
	if err := d.live.setOutput(first); err != nil {
		t.Fatal(err)
	}
	f, err := d.live.runFolder("订单 01")
	if err != nil {
		t.Fatal(err)
	}
	d.live.preview = &edge.Preview{Revision: 7}
	d.live.opts = edge.CaptureOptions{Output: first, Folder: f}
	if err := d.pairing.setOutput(second); err != nil {
		t.Fatal(err)
	}
	liveRequest(t, h, "/default", "{}", 409)
	liveRequest(t, h, "/output", "{}", 409)
	if s := liveRequest(t, h, "", "", 200); s.Output != first || s.Destination != filepath.Join(first, f.Name) {
		t.Fatal("preference change redirected pending preview")
	}
	liveRequest(t, h, "/discard", `{"revision":7}`, 200)
	if entries, err := os.ReadDir(first); err != nil || len(entries) != 0 {
		t.Fatal("preview discard created evidence")
	}
	if s := liveRequest(t, h, "", "", 200); s.Output != second || s.Destination != "" {
		t.Fatal("discarded preview still pinned")
	}
}

func TestReportAutoNameAndOpenFailure(t *testing.T) {
	o := newReportTask(newReportFolders(t.TempDir()))
	f, err := o.runFolder("   ")
	g, err2 := o.runFolder("")
	if err != nil || err2 != nil || !regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[a-f0-9]{8}$`).MatchString(f.Name) || f.Name == g.Name || !f.CreateParent {
		t.Fatal("automatic name was not unique")
	}
	o.autoOpen = true
	o.open = func(path string) error { return errors.New("private detail") }
	o.start(comparison.Options{Mode: "replay", Source: desktopPairSource(t), Output: o.state.Paths["output"], Folder: f})
	<-o.done
	if o.state.Result == nil || o.state.Error != "" || o.state.OpenWarning == "" || strings.Contains(o.state.OpenWarning, "private") {
		t.Fatal("open failure lost report or disclosed private error")
	}
	if o.state.Result.Report != filepath.Join(o.state.Paths["output"], f.Name, "report.html") {
		t.Fatal("wrong default report path")
	}
	if err := os.Remove(o.state.Result.Report); err != nil {
		t.Fatal(err)
	}
	o.open = func(string) error { t.Fatal("missing report opened"); return nil }
	if o.openReport() == nil {
		t.Fatal("missing report accepted")
	}
}
