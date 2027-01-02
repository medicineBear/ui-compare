package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopOffline(t *testing.T) {
	d := newDesktop()
	t.Cleanup(d.shutdown)
	o := d.offline
	out := t.TempDir()
	o.pick = func(field string) (string, error) {
		if field == "output" {
			return out, nil
		}
		return "build/appicon.png", nil
	}
	var opened string
	o.open = func(path string) error { opened = path; return nil }
	h := d.assets()
	api := func(suffix string, code int) taskState {
		t.Helper()
		method := "POST"
		if suffix == "" {
			method = "GET"
		}
		res := httptest.NewRecorder()
		h.ServeHTTP(res, httptest.NewRequest(method, "/api/offline"+suffix, nil))
		if res.Code != code {
			t.Fatalf("%s: %d %s", suffix, res.Code, res.Body)
		}
		var state taskState
		if code == 200 {
			if err := json.Unmarshal(res.Body.Bytes(), &state); err != nil {
				t.Fatal(err)
			}
		}
		return state
	}
	api("/open", 400)
	api("/pick?field=invalid", 400)
	api("/run?mode=images&threshold=12&before=a&after=b&output=x", 400)
	for _, k := range []string{"before", "after", "output"} {
		api("/pick?field="+k, 200)
	}
	api("/run?mode=demo&threshold=256", 400)
	if !api("/run?mode=images&threshold=12", 200).Running {
		t.Fatal("did not start")
	}
	<-o.done
	state := api("", 200)
	if state.Running || state.Result == nil || state.Result.Verdict != "no_change" || state.Result.Comparable == 0 {
		t.Fatalf("%+v", state)
	}
	api("/open?path=another.html", 200)
	if opened != state.Result.Report || filepath.Dir(filepath.Dir(opened)) != out {
		t.Fatal("did not open own report")
	}
	if _, err := os.Stat(opened); err != nil {
		t.Fatal(err)
	}
	api("/run?mode=demo&threshold=12", 200)
	api("/run?mode=demo&threshold=12", 409)
	api("/cancel", 200)
	<-o.done
	state = api("", 200)
	if state.Running || state.Result != nil || state.Error != "操作者取消" {
		t.Fatalf("cancel: %+v", state)
	}
	api("/open", 400)
}

func TestPickSpecForPDF(t *testing.T) {
	for _, tc := range []struct {
		mode, field string
		want        pickSpec
	}{
		{"pdf", "before", pickSpec{Title: "选择旧版 PDF", FilterLabel: "PDF", FilterPattern: "*.pdf"}},
		{"pdf", "after", pickSpec{Title: "选择新版 PDF", FilterLabel: "PDF", FilterPattern: "*.pdf"}},
		{"pdf", "output", pickSpec{Title: "选择报告保存目录", Dir: true}},
		{"images", "before", pickSpec{Title: "选择已脱敏的旧版 PNG", FilterLabel: "PNG", FilterPattern: "*.png"}},
		{"images", "after", pickSpec{Title: "选择已脱敏的新版 PNG", FilterLabel: "PNG", FilterPattern: "*.png"}},
		{"replay", "source", pickSpec{Title: "选择含 before 和 after 的原任务目录", Dir: true}},
		{"images", "output", pickSpec{Title: "选择报告保存目录", Dir: true}},
		{"images", "scene", pickSpec{Title: "选择场景配置文件", FilterLabel: "JSON", FilterPattern: "*.json"}},
	} {
		if got := pickSpecFor(tc.mode, tc.field); got != tc.want {
			t.Errorf("pickSpecFor(%q, %q) = %+v, want %+v", tc.mode, tc.field, got, tc.want)
		}
	}
}

func TestDesktopOfflinePDF(t *testing.T) {
	d := newDesktop()
	t.Cleanup(d.shutdown)
	o := d.offline
	out := t.TempDir()
	before := pdfCLIFixture(t, "multipage.pdf")
	after := pdfCLIFixture(t, "multipage_changed.pdf")
	o.pick = func(field string) (string, error) {
		if field == "before" || field == "after" {
			if o.pickMode != "pdf" {
				t.Fatalf("pick mode = %q, want pdf", o.pickMode)
			}
		}
		switch field {
		case "output":
			return out, nil
		case "after":
			return after, nil
		default:
			return before, nil
		}
	}
	h := d.assets()
	api := func(suffix string, code int) taskState {
		t.Helper()
		method := "POST"
		if suffix == "" {
			method = "GET"
		}
		res := httptest.NewRecorder()
		h.ServeHTTP(res, httptest.NewRequest(method, "/api/offline"+suffix, nil))
		if res.Code != code {
			t.Fatalf("%s: %d %s", suffix, res.Code, res.Body)
		}
		var state taskState
		if code == 200 {
			if err := json.Unmarshal(res.Body.Bytes(), &state); err != nil {
				t.Fatal(err)
			}
		}
		return state
	}
	if state := api("", 200); state.Mode != "images" || state.DPI != 144 {
		t.Fatalf("initial state = %+v", state)
	}
	api("/run?mode=pdf&threshold=12&dpi=144", 400)
	for _, field := range []string{"before", "after", "output"} {
		api("/pick?field="+field+"&mode=pdf", 200)
	}
	for _, suffix := range []string{
		"/run?mode=pdf&threshold=256&dpi=144",
		"/run?mode=pdf&threshold=12&dpi=19",
		"/run?mode=pdf&threshold=12&dpi=601",
		"/run?mode=pdf&threshold=12&dpi=abc",
	} {
		api(suffix, 400)
	}
	started := api("/run?mode=pdf&threshold=12&dpi=72", 200)
	if !started.Running || started.Mode != "pdf" || started.DPI != 72 {
		t.Fatalf("started = %+v", started)
	}
	<-o.done
	state := api("", 200)
	if state.Running || state.Error != "" || state.Mode != "pdf" || state.DPI != 72 ||
		state.Result == nil || state.Result.Status != "complete" || state.Result.Verdict != "changed" ||
		state.Result.Regions != 2 || state.Result.Comparable != 15200 || state.Result.Changed != 900 {
		t.Fatalf("pdf state = %+v", state)
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(state.Result.Report), "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Environment struct {
			DPI int `json:"dpi"`
		} `json:"environment"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil || manifest.Environment.DPI != 72 {
		t.Fatalf("manifest DPI = %+v err=%v", manifest.Environment, err)
	}
	report, err := os.ReadFile(state.Result.Report)
	if err != nil || !strings.Contains(string(report), "PDF 第 1 页") {
		t.Fatalf("report missing PDF region: %v", err)
	}
}

func TestCLI(t *testing.T) {
	out := t.TempDir()
	var buf bytes.Buffer
	for _, tc := range []struct {
		args    []string
		code    int
		message string
	}{
		{[]string{"demo", "--threshold", "300"}, 1, "阈值"},
		{[]string{"images", "build/appicon.png", "build/appicon.png"}, 0, "complete no_change"},
		{[]string{"demo", "--missing"}, 2, "partial changed"},
		{[]string{"replay", filepath.Join(out, "absent")}, 1, "原任务目录"},
	} {
		buf.Reset()
		code := runCLI(t.Context(), append(tc.args, "--output", out), &buf)
		if code != tc.code || !strings.Contains(buf.String(), tc.message) {
			t.Fatalf("%v: %d %s", tc.args, code, buf.String())
		}
	}
}
