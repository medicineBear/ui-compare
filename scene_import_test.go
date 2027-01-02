package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ui-compare/internal/comparison"
	"ui-compare/internal/edge"
	"ui-compare/internal/fixtures"
)

const importedSceneJSON = `{
	"scenario":"imported scene",
	"before":"https://old.test/orders?token=PRIVATE#frag",
	"after":"https://new.test/portal?session=PRIVATE#hidden",
	"allow":["https://extra.test/path?token=PRIVATE"],
	"scope":"dialog",
	"dialogSelector":{"before":".old-private","after":".new-private"},
	"ignoreTime":"seconds",
	"defaultMasks":true,
	"valueMasks":{"dates":true,"rules":["PRIVATE-{数字}"]},
	"state":{"selector":"#private-state"},
	"masks":[{"selector":"#private-mask"}],
	"regions":[{"key":"PrivateRegion","selector":".private-selector"}],
	"pending":[{"side":"before","id":"R001","category":"ambiguous","target":{"selector":".private-pending"}}],
	"maxTiles":7,"timeout":42
}`

var sceneSecrets = []string{
	"PRIVATE", "/orders", "/portal", "frag", "hidden", ".old-private", ".new-private",
	"private-state", "private-mask", "private-selector", "private-pending", "PrivateRegion",
}

func sceneFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "private-scene.json")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func captureRequest(t *testing.T, h http.Handler, action, body string, code int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/capture"+action, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != code || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%s: unexpected %d %s", action, w.Code, w.Body.String())
	}
	for _, secret := range sceneSecrets {
		if strings.Contains(w.Body.String(), secret) {
			t.Fatalf("%s leaked %q in response", action, secret)
		}
	}
	return w
}

func captureState(t *testing.T, h http.Handler) liveState {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/capture", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("state: %d %s", w.Code, w.Body.String())
	}
	for _, secret := range sceneSecrets {
		if strings.Contains(w.Body.String(), secret) {
			t.Fatalf("state leaked %q", secret)
		}
	}
	var state liveState
	if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	return state
}

func TestDesktopSceneImportRequests(t *testing.T) {
	d := newDesktopAt(t.TempDir())
	t.Cleanup(d.shutdown)
	h := d.assets()
	path := sceneFile(t, importedSceneJSON)
	var picked string
	d.live.pick = func(field string) (string, error) {
		if field != "scene" {
			t.Fatalf("wrong native dialog %q", field)
		}
		picked = field
		return path, nil
	}
	if s := captureState(t, h); s.Import != nil || s.Running || s.Error != "" {
		t.Fatal("unexpected initial state")
	}
	w := captureRequest(t, h, "/import", "{}", http.StatusOK)
	var state liveState
	if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	summary := state.Import
	if picked != "scene" || summary == nil || summary.Revision == 0 || summary.Scenario != "imported scene" ||
		summary.Before != "https://old.test" || summary.After != "https://new.test" || summary.Scope != "dialog" ||
		summary.Discover || summary.Regions != 1 || summary.Pending != 1 || summary.Masks != 1 ||
		summary.ValueMasks != 1 || !summary.Dates || summary.Allow != 1 || summary.Issues != 0 ||
		!summary.State || !summary.Dialog || summary.IgnoreTime != "seconds" || !summary.DefaultMasks ||
		summary.MaxTiles != 7 || summary.Timeout != 42 {
		t.Fatalf("unexpected summary %+v", summary)
	}

	// Invalid imports must not replace the staged config, alter bindings or
	// echo the selected path, URL details, selectors or mask text.
	for _, tc := range []struct {
		name, path, want string
		error            bool
	}{
		{"broken", sceneFile(t, `{invalid`), "JSON 无效", false},
		{"duplicate", sceneFile(t, `{"scenario":"a","scenario":"b","before":"https://a/","after":"https://b/"}`), "重复项", false},
		{"selector", sceneFile(t, `{"scenario":"a","before":"https://a/","after":"https://b/","masks":[{"selector":" "}]}`), "锚点", false},
		{"region", sceneFile(t, `{"scenario":"a","before":"https://a/","after":"https://b/","regions":[{"key":"","selector":"main"}]}`), "区域名", false},
		{"missing", filepath.Join(t.TempDir(), "missing.json"), "无法读取配置文件", false},
		{"directory", t.TempDir(), "无法读取配置文件", false},
		{"picker", "", "选择窗口", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d.live.pick = func(field string) (string, error) {
				if field != "scene" {
					t.Fatal("wrong dialog")
				}
				if tc.error {
					return "", errors.New("dialog failed")
				}
				return tc.path, nil
			}
			code := http.StatusBadRequest
			if tc.error {
				code = http.StatusConflict
			}
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/capture/import", strings.NewReader("{}"))
			req.Header.Set("Content-Type", "application/json")
			h.ServeHTTP(w, req)
			if w.Code != code || !strings.Contains(w.Body.String(), tc.want) ||
				tc.path != "" && strings.Contains(w.Body.String(), tc.path) || strings.Contains(w.Body.String(), "PRIVATE") {
				t.Fatalf("unexpected import failure: %d %s", w.Code, w.Body.String())
			}
			if current := captureState(t, h); current.Import == nil || current.Import.Revision != summary.Revision {
				t.Fatal("failed import changed the staged config")
			}
		})
	}

	d.live.pick = func(string) (string, error) { return path, nil }
	large := filepath.Join(t.TempDir(), "large.json")
	if err := os.WriteFile(large, make([]byte, 4<<20+1), 0600); err != nil {
		t.Fatal(err)
	}
	d.live.pick = func(string) (string, error) { return large, nil }
	w = captureRequest(t, h, "/import", "{}", http.StatusBadRequest)
	if !strings.Contains(w.Body.String(), "无法读取配置文件") {
		t.Fatal("oversized file accepted")
	}

	// Cancelling the picker leaves the previous import untouched.
	d.live.pick = func(string) (string, error) { return "", nil }
	if s := captureRequest(t, h, "/import", "{}", http.StatusOK); s == nil {
		t.Fatal("cancel response missing")
	}
	if current := captureState(t, h); current.Import == nil || current.Import.Revision != summary.Revision {
		t.Fatal("cancelled picker changed the staged config")
	}
	// Malformed requests still fail closed.
	captureRequest(t, h, "/import", "{} {}", http.StatusBadRequest)
	captureRequest(t, h, "/import", `{"unknown":true}`, http.StatusBadRequest)
	d.live.picking = true
	captureRequest(t, h, "/import", "{}", http.StatusConflict)
	d.live.picking = false
	d.live.preview = &edge.Preview{}
	captureRequest(t, h, "/import", "{}", http.StatusConflict)
	d.live.preview = nil

	captureRequest(t, h, "/clearimport", "{}", http.StatusOK)
	if current := captureState(t, h); current.Import != nil {
		t.Fatal("clear left staged config")
	}
	run := `{"before":"a","after":"b","review":"r","confirmed":true,"threshold":12,"importRevision":` +
		jsonNumber(summary.Revision) + `}`
	captureRequest(t, h, "/run", run, http.StatusBadRequest)
}

func jsonNumber(v uint64) string {
	data, _ := json.Marshal(v)
	return string(data)
}

func TestDesktopSceneImportApply(t *testing.T) {
	d := newDesktopAt(t.TempDir())
	t.Cleanup(d.shutdown)
	h := d.assets()
	out := t.TempDir()
	path := sceneFile(t, importedSceneJSON)
	d.live.pick = func(field string) (string, error) {
		switch field {
		case "scene":
			return path, nil
		case "output":
			return out, nil
		default:
			t.Fatalf("wrong native dialog %q", field)
			return "", nil
		}
	}
	captureRequest(t, h, "/output", "{}", http.StatusOK)
	var got edge.CaptureOptions
	d.live.captureFn = func(_ context.Context, opts edge.CaptureOptions, notify func(comparison.Progress)) (*comparison.Result, error) {
		got = opts
		if notify != nil {
			notify(comparison.Progress{Stage: "测试", Percent: 50})
		}
		return nil, nil
	}
	importState := func() liveState {
		t.Helper()
		w := captureRequest(t, h, "/import", "{}", http.StatusOK)
		var state liveState
		if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil || state.Import == nil {
			t.Fatalf("missing import summary: %v %s", err, w.Body.String())
		}
		return state
	}
	state := importState()
	rev := state.Import.Revision
	run := func(extra string, code int) *httptest.ResponseRecorder {
		t.Helper()
		body := `{"before":"a","after":"b","review":"r","confirmed":true,"threshold":12,"runName":"导入 01","autoOpen":true,"importRevision":` +
			jsonNumber(rev) + extra + `}`
		return captureRequest(t, h, "/run", body, code)
	}

	// Missing binding or probe permission must be rejected before consuming.
	missingAccess := `{"threshold":12,"runName":"导入 01","autoOpen":true,"importRevision":` + jsonNumber(rev) + `}`
	w := captureRequest(t, h, "/run", missingAccess, http.StatusBadRequest)
	if !strings.Contains(w.Body.String(), "绑定") {
		t.Fatal("unbound request lacked a clear prompt")
	}
	if state := captureState(t, h); state.Import == nil || state.Import.Revision != rev {
		t.Fatal("failed validation consumed the import")
	}
	// Bad output threshold keeps the import available for correction.
	w = captureRequest(t, h, "/run",
		`{"before":"a","after":"b","review":"r","confirmed":true,"threshold":256,"importRevision":`+jsonNumber(rev)+`}`,
		http.StatusBadRequest)
	if !strings.Contains(w.Body.String(), "阈值") {
		t.Fatal("threshold validation missing")
	}
	if state := captureState(t, h); state.Import == nil || state.Import.Revision != rev {
		t.Fatal("threshold failure consumed the import")
	}

	// Client-supplied scope/masks are ignored when a validated file is used.
	w = run(`,"scope":"manual","ignoreTime":"time","defaultMasks":false,"valueMasks":{"dates":false,"rules":["UI-RULE"]}`, http.StatusOK)
	var started liveState
	if err := json.Unmarshal(w.Body.Bytes(), &started); err != nil || !started.Running || started.Scope != "dialog" || started.Import != nil {
		t.Fatalf("import was not consumed on start: %v %+v", err, started)
	}
	select {
	case <-d.live.done:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not finish")
	}
	cfg := got.Config
	if cfg == nil || cfg.Scenario != "imported scene" || cfg.Before != "https://old.test/orders?token=PRIVATE#frag" ||
		cfg.After != "https://new.test/portal?session=PRIVATE#hidden" || cfg.Scope != "dialog" ||
		cfg.DialogSelectors() != [2]string{".old-private", ".new-private"} ||
		cfg.IgnoreTime != "seconds" || !cfg.DefaultMasks || !cfg.ValueMasks.Dates ||
		len(cfg.ValueMasks.Rules) != 1 || cfg.ValueMasks.Rules[0] != "PRIVATE-{数字}" ||
		cfg.State == nil || cfg.State.For("before").Selector != "#private-state" ||
		len(cfg.Masks) != 1 || cfg.Masks[0].For("after").Selector != "#private-mask" ||
		len(cfg.Regions) != 1 || cfg.Regions[0].Key != "PrivateRegion" || cfg.Regions[0].For("before").Selector != ".private-selector" ||
		len(cfg.Pending) != 1 || cfg.Pending[0].Key != "Single-before-R001" ||
		len(cfg.Allow) != 1 || cfg.Allow[0] != "https://extra.test" || cfg.MaxTiles != 7 || cfg.Timeout != 42 {
		t.Fatalf("file config not applied: %+v", cfg)
	}
	if got.Access.Pair != (edge.Pair{Before: "a", After: "b"}) || got.Access.Review != "r" || !got.Access.Confirmed ||
		got.Scope != "dialog" || got.Threshold != 12 || got.Output != out || got.Folder == nil ||
		got.Folder.Name != "导入 01" || got.Auto {
		t.Fatalf("request options lost: %+v", got)
	}
	// The consumed revision cannot be replayed.
	captureRequest(t, h, "/run", `{"before":"a","after":"b","review":"r","confirmed":true,"threshold":12,"importRevision":`+jsonNumber(rev)+`}`, http.StatusBadRequest)
	if state := captureState(t, h); state.Import != nil || state.Running || state.Error != "" || state.Scope != "dialog" {
		t.Fatalf("unexpected final state %+v", state)
	}

	// Cancelling an imported capture leaves no staged config behind.
	startedCh := make(chan struct{})
	d.live.captureFn = func(ctx context.Context, opts edge.CaptureOptions, _ func(comparison.Progress)) (*comparison.Result, error) {
		if opts.Config == nil {
			t.Error("cancel fixture did not receive config")
		}
		close(startedCh)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	state = importState()
	rev = state.Import.Revision
	captureRequest(t, h, "/run", `{"before":"a","after":"b","review":"r","confirmed":true,"threshold":12,"importRevision":`+jsonNumber(rev)+`}`, http.StatusOK)
	<-startedCh
	captureRequest(t, h, "/import", "{}", http.StatusConflict)
	captureRequest(t, h, "/cancel", "{}", http.StatusOK)
	select {
	case <-d.live.done:
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled worker did not exit")
	}
	if state := captureState(t, h); state.Running || state.Error != "已取消采集" || state.Import != nil || state.Scope != "dialog" {
		t.Fatalf("cancel left state %+v", state)
	}
}

func TestDesktopSceneImportClearRejectsStaleRevision(t *testing.T) {
	d := newDesktopAt(t.TempDir())
	t.Cleanup(d.shutdown)
	h := d.assets()
	path := sceneFile(t, importedSceneJSON)
	d.live.pick = func(string) (string, error) { return path, nil }
	var calls atomic.Int32
	d.live.captureFn = func(context.Context, edge.CaptureOptions, func(comparison.Progress)) (*comparison.Result, error) {
		calls.Add(1)
		return nil, nil
	}
	w := captureRequest(t, h, "/import", "{}", http.StatusOK)
	var state liveState
	if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil || state.Import == nil {
		t.Fatal("import missing")
	}
	captureRequest(t, h, "/clearimport", "{}", http.StatusOK)
	if state := captureState(t, h); state.Import != nil {
		t.Fatal("clear kept import")
	}
	captureRequest(t, h, "/run", `{"before":"a","after":"b","review":"r","confirmed":true,"threshold":12,"importRevision":1}`, http.StatusBadRequest)
	if calls.Load() != 0 {
		t.Fatal("cleared or stale import started capture")
	}
}

func TestLocalDesktopSceneImport(t *testing.T) {
	if os.Getenv("UI_COMPARE_EDGE") != "1" {
		t.Skip("set UI_COMPARE_EDGE=1 for isolated Edge integration test")
	}
	site, err := fixtures.New(false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer site.Close()
	options, ok := site.Options()
	if !ok {
		t.Fatal("invalid synthetic site")
	}
	manager, access, err := edge.StartDemo(t.Context(), site, true)
	if err != nil {
		t.Fatal(err)
	}
	d := newDesktopAt(t.TempDir())
	d.edge.Shutdown()
	d.edge = manager
	d.live = newLiveTasks(manager, d.live.folders)
	defer d.shutdown()
	h := d.assets()
	outDir := t.TempDir()
	configPath := ""
	d.live.pick = func(field string) (string, error) {
		switch field {
		case "scene":
			return configPath, nil
		case "output":
			return outDir, nil
		default:
			t.Fatalf("wrong native dialog %q", field)
			return "", nil
		}
	}
	captureRequest(t, h, "/output", "{}", http.StatusOK)
	const frames = `["iframe[title=outer]","iframe[title=inner]"]`
	const region = `{"key":"Imported","frames":` + frames + `,"selector":".grid","insets":[40,100,0,0]}`
	writeConfig := func(extra string) {
		t.Helper()
		data := `{"scenario":"imported-local","before":` + jsonString(options.Before) +
			`,"after":` + jsonString(options.After) +
			`,"allow":[` + jsonString(options.Embedded+"/path?token=PRIVATE#frag") + `],` +
			`"scope":"page","ignoreTime":"seconds","defaultMasks":true,` +
			`"valueMasks":{"rules":["PRIVATE-RULE"]},` +
			`"state":{"selector":"h3"},` +
			`"masks":[{"selector":"input"}],` + extra + `}`
		configPath = sceneFile(t, data)
	}
	importScene := func() uint64 {
		t.Helper()
		w := captureRequest(t, h, "/import", "{}", http.StatusOK)
		var state liveState
		if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil || state.Import == nil {
			t.Fatalf("import missing: %v %s", err, w.Body.String())
		}
		origin := strings.TrimSuffix(options.Before, "/before/")
		if state.Import.Scenario != "imported-local" || state.Import.Scope != "page" ||
			state.Import.Before != origin || state.Import.After != strings.TrimSuffix(options.After, "/after/") ||
			strings.Contains(w.Body.String(), "PRIVATE") {
			t.Fatalf("unexpected import summary %+v", state.Import)
		}
		return state.Import.Revision
	}
	runImported := func(rev uint64, name string) liveState {
		t.Helper()
		body, err := json.Marshal(map[string]any{
			"before": access.Before, "after": access.After, "review": access.Review, "confirmed": true,
			"threshold": 12, "runName": name, "autoOpen": false, "importRevision": rev,
		})
		if err != nil {
			t.Fatal(err)
		}
		w := captureRequest(t, h, "/run", string(body), http.StatusOK)
		var started liveState
		if err := json.Unmarshal(w.Body.Bytes(), &started); err != nil || !started.Running || started.Import != nil {
			t.Fatalf("imported capture did not start: %v %+v", err, started)
		}
		select {
		case <-d.live.done:
		case <-time.After(120 * time.Second):
			t.Fatal("imported capture timed out")
		}
		return captureState(t, h)
	}

	writeConfig(`"regions":[` + region + `]`)
	state := runImported(importScene(), "导入 01")
	resultError := state.Error
	if state.Result != nil {
		resultError += fmt.Sprintf(" status=%s comparison=%s verdict=%s regions=%d changed=%d",
			state.Result.Status, state.Result.ComparisonStatus, state.Result.Verdict, state.Result.Regions, state.Result.Changed)
	}
	if state.Error != "" || state.Scope != "page" || state.Result == nil || state.Result.Status != "complete" ||
		state.Result.Verdict != "changed" || state.Result.Regions != 2 || state.Result.Changed < 800 ||
		state.Import != nil {
		t.Fatalf("imported capture failed: %s", resultError)
	}
	result := state.Result
	taskDir := filepath.Dir(result.Report)
	full := liveResult(t, taskDir)
	if full.Scenario != "imported-local" || full.IgnoreTime != "seconds" {
		t.Fatalf("file scenario or mask mode lost: %+v", full)
	}
	if _, err := os.Stat(filepath.Join(taskDir, "scene.auto.local.json")); !os.IsNotExist(err) {
		t.Fatal("configured import unexpectedly discovered")
	}
	err = filepath.WalkDir(taskDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || strings.HasSuffix(path, ".png") {
			return err
		}
		data, err := os.ReadFile(path)
		for _, secret := range []string{"PRIVATE", "iframe[title=outer]", "iframe[title=inner]", ".grid", `"header"`, "h3"} {
			if strings.Contains(string(data), secret) {
				t.Fatalf("imported config leaked %q into %s", secret, entry.Name())
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	// A pending single-sided target is captured as reviewable evidence.
	writeConfig(`"regions":[],"pending":[{"side":"before","id":"R001","category":"removed","target":{"frames":` +
		frames + `,"selector":".grid"}}]`)
	state = runImported(importScene(), "导入待确认")
	if state.Error != "" || state.Result == nil || state.Result.ComparisonStatus != "review" {
		t.Fatalf("pending single evidence missing: %+v", state)
	}
	taskDir = filepath.Dir(state.Result.Report)
	if full := liveResult(t, taskDir); full.SingleCounts["removed"] != 1 {
		t.Fatalf("pending single evidence missing: %+v", full.SingleCounts)
	}

	// Missing the external frame origin in allow is rejected without images.
	outDir = t.TempDir()
	captureRequest(t, h, "/output", "{}", http.StatusOK)
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	fields["allow"] = []string{}
	fields["regions"] = []any{}
	delete(fields, "pending")
	denied, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	configPath = sceneFile(t, string(denied))
	state = runImported(importScene(), "导入越权")
	if state.Error == "" || !strings.Contains(state.Error, "未授权") || state.Result != nil || state.Import != nil {
		t.Fatalf("unauthorized import was not rejected: %+v", state)
	}
	assertNoShots(t, filepath.Join(outDir, "导入越权"))
}

func jsonString(value string) string {
	data, _ := json.Marshal(value)
	return string(data)
}
