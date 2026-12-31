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
