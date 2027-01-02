package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"ui-compare/internal/capture"
)

const testProfile = `{"ignoreTime":"seconds","valueMasks":{"dates":true,"rules":[" synthetic-{数字} ","synthetic-{数字}"]}}`

func TestMaskProfiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "profiles")
	s := &maskStore{path: dir}
	var rev string
	run := func(action, name, next string) maskReply {
		t.Helper()
		reply, err := s.handle(action, maskRequest{Revision: rev, Name: name, Next: next, Profile: json.RawMessage(testProfile)})
		if err != nil {
			t.Fatalf("action %s: %v", action, err)
		}
		if reply.Revision != "" {
			rev = reply.Revision
		}
		return reply
	}
	if len(run("list", "", "").Names) > 0 || len(run("check", "", "").Profile.ValueMasks.Rules) != 1 {
		t.Fatal("did not normalize temporary profile")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("temporary settings created profile directory")
	}
	r := run("save", " A ", "")
	if !slices.Equal(r.Names, []string{"A"}) || r.Profile != nil {
		t.Fatal("save exposed rules")
	}
	if _, err := s.handle("save", maskRequest{Name: "A", Revision: rev, Profile: json.RawMessage(testProfile)}); err != errMaskDuplicate {
		t.Fatal("overwritten profile without explicit action")
	}
	run("save", "B", "")
	if _, err := s.handle("rename", maskRequest{Name: "A", Next: "B", Revision: rev}); err != errMaskDuplicate {
		t.Fatal("overwritten profile during rename")
	}
	run("rename", "A", "新方案")
	run("replace", "新方案", "")
	run("delete", "B", "")
	s = &maskStore{path: dir}
	if !slices.Equal(run("list", "", "").Names, []string{"新方案"}) {
		t.Fatal("restart did not preserve profiles")
	}
	p := run("load", "新方案", "").Profile
	if p == nil || p.IgnoreTime != "seconds" || !p.ValueMasks.Dates || !slices.Equal(p.ValueMasks.Rules, []string{"synthetic-{数字}"}) {
		t.Fatal("profile mismatch")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, maskFile))
		if err != nil || info.Mode().Perm()&0077 != 0 {
			t.Fatal("unrestricted profile permissions")
		}
	}
}

func TestMaskProfilesElementRulesCompatibility(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, maskFile)
	legacy := `{"Legacy":{"ignoreTime":"off","valueMasks":{"dates":false,"rules":["legacy-{数字}"]}}}`
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	s := &maskStore{path: dir}
	list, err := s.handle("list", maskRequest{})
	if err != nil || !slices.Equal(list.Names, []string{"Legacy"}) {
		t.Fatalf("legacy profile not listed: %v", err)
	}
	loaded, err := s.handle("load", maskRequest{Revision: list.Revision, Name: "Legacy"})
	if err != nil || loaded.Profile == nil || loaded.Profile.DefaultMasks ||
		!slices.Equal(loaded.Profile.ValueMasks.Rules, []string{"legacy-{数字}"}) {
		t.Fatal("legacy profile did not load")
	}
	element := `{"ignoreTime":"seconds","defaultMasks":true,"valueMasks":{"dates":false,"rules":[" class:order-row ","tag:iframe","class:order-row","class:row_2-3"]}}`
	checked, err := s.handle("check", maskRequest{Profile: json.RawMessage(element)})
	if err != nil || checked.Profile == nil || !checked.Profile.DefaultMasks ||
		!slices.Equal(checked.Profile.ValueMasks.Rules, []string{"class:order-row", "tag:iframe", "class:row_2-3"}) {
		t.Fatal("temporary element rules did not normalize")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != legacy {
		t.Fatal("temporary rules changed the profile file")
	}
	saved, err := s.handle("save", maskRequest{Revision: list.Revision, Name: "Element", Profile: json.RawMessage(element)})
	if err != nil || !slices.Equal(saved.Names, []string{"Element", "Legacy"}) {
		t.Fatalf("element profile not saved: %v", err)
	}
	restarted := &maskStore{path: dir}
	after, err := restarted.handle("list", maskRequest{})
	if err != nil || !slices.Equal(after.Names, []string{"Element", "Legacy"}) {
		t.Fatal("restart did not preserve saved element profile")
	}
	got, err := restarted.handle("load", maskRequest{Revision: after.Revision, Name: "Element"})
	if err != nil || got.Profile == nil || !got.Profile.DefaultMasks ||
		!slices.Equal(got.Profile.ValueMasks.Rules, []string{"class:order-row", "tag:iframe", "class:row_2-3"}) {
		t.Fatal("saved element profile changed after restart")
	}
	old, err := restarted.handle("load", maskRequest{Revision: after.Revision, Name: "Legacy"})
	if err != nil || old.Profile == nil || old.Profile.DefaultMasks ||
		!slices.Equal(old.Profile.ValueMasks.Rules, []string{"legacy-{数字}"}) {
		t.Fatal("legacy profile changed after saving element profile")
	}
	if _, err := restarted.handle("check", maskRequest{
		Profile: json.RawMessage(`{"ignoreTime":"off","defaultMasks":null,"valueMasks":{"dates":false,"rules":[]}}`)}); err != errMaskFormat {
		t.Fatal("accepted null default mask switch")
	}
	for _, invalid := range []string{
		`{"ignoreTime":"off","valueMasks":{"dates":false,"rules":["class:row:hover"]}}`,
		`{"ignoreTime":"off","valueMasks":{"dates":false,"rules":["tag:input[type=text]"]}}`,
		`{"ignoreTime":"off","valueMasks":{"dates":false,"rules":["class:$(alert(1))"]}}`,
	} {
		if _, err := restarted.handle("check", maskRequest{Profile: json.RawMessage(invalid)}); !errors.Is(err, capture.ErrMask) {
			t.Fatalf("accepted invalid element profile %q", invalid)
		}
	}
	badDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(badDir, maskFile), []byte(
		`{"A":{"ignoreTime":"off","valueMasks":{"dates":false,"rules":["class:row:hover"]}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := (&maskStore{path: badDir}).handle("list", maskRequest{}); err != errMaskRead {
		t.Fatal("accepted corrupt file with invalid element rule")
	}
}

func TestMaskProfileFileLimits(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, maskFile), []byte(strings.Repeat(" ", maskFileLimit+1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := (&maskStore{path: dir}).handle("list", maskRequest{}); err != errMaskRead {
		t.Fatal("oversized profile file accepted")
	}
	writeDir := t.TempDir()
	root, err := os.OpenRoot(writeDir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	rules := make([]string, 256)
	for i := range rules {
		rules[i] = fmt.Sprintf("tag:t%03d%s", i, strings.Repeat("a", 120))
	}
	items := maskProfiles{}
	for i := range 80 {
		items[fmt.Sprintf("Profile %03d", i)] = capture.MaskOptions{
			IgnoreTime: "off", ValueMasks: capture.ValueMasks{Rules: rules}}
	}
	if _, err := writeMaskProfiles(root, items, [32]byte{}); err != errMaskWrite {
		t.Fatal("oversized profile set accepted")
	}
	if _, err := os.Stat(filepath.Join(writeDir, maskFile)); !os.IsNotExist(err) {
		t.Fatal("oversized profile set was written")
	}
}

func TestMaskCorruptionAndStaleWriter(t *testing.T) {
	dir := t.TempDir()
	a, b := &maskStore{path: dir}, &maskStore{path: dir}
	ra, _ := a.handle("list", maskRequest{})
	rb, _ := b.handle("list", maskRequest{})
	ra, err := a.handle("save", maskRequest{Revision: ra.Revision, Name: "one", Profile: json.RawMessage(testProfile)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.handle("save", maskRequest{Revision: rb.Revision, Name: "two", Profile: json.RawMessage(testProfile)}); err != errMaskStale {
		t.Fatal("missed another writer")
	}
	if err = os.WriteFile(filepath.Join(dir, maskFile+".tmp"), []byte("busy"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = a.handle("delete", maskRequest{Revision: ra.Revision, Name: "one"}); err != errMaskWrite {
		t.Fatal("wrote over writer lock")
	}
	if data, _ := os.ReadFile(filepath.Join(dir, maskFile+".tmp")); string(data) != "busy" {
		t.Fatal("altered writer lock")
	}
	if err = os.Remove(filepath.Join(dir, maskFile+".tmp")); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"broken", "null", "[]", `{"A":null}`, `{"A":` + testProfile + `,"A":` + testProfile + `}`, `{"bad":{"ignoreTime":"off","valueMasks":{"rules":null}}}`, `{"A":{"ignoreTime":"all","valueMasks":{}}}`, `{"A":{"ignoreTime":"seconds","valueMasks":{"unknown":true}}}`, `{"A":{"ignoreTime":"off","valueMasks":{"rules":["{编号}"]}}}`, `{"A":{"ignoreTime":"off","defaultMasks":null,"valueMasks":{}}}`, `{"A":{"ignoreTime":"off","defaultMasks":"yes","valueMasks":{}}}`, `{"A":{"ignoreTime":"off","defaultMasks":true,"valueMasks":{},"unknown":true}}`, `{"A":{"ignoreTime":"off","defaultMasks":true,"defaultMasks":false,"valueMasks":{}}}`} {
		path := filepath.Join(dir, maskFile)
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = a.handle("list", maskRequest{}); err != errMaskRead {
			t.Fatal("accepted corrupt file")
		}
		if _, err = a.handle("delete", maskRequest{Revision: ra.Revision, Name: "one"}); err != errMaskRead {
			t.Fatal("modified corrupt file")
		}
		if data, _ := os.ReadFile(path); string(data) != bad {
			t.Fatal("corrupt original lost")
		}
		if _, err = a.handle("check", maskRequest{Profile: json.RawMessage(testProfile)}); err != nil {
			t.Fatal("temporary use disabled")
		}
	}
}

func TestMaskProfileAPI(t *testing.T) {
	dir := t.TempDir()
	s := &maskStore{path: dir}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/masks/{action}", s.serve)
	for _, test := range []struct {
		action, media, body string
		code                int
	}{
		{"list", "application/json", "{}", 200},
		{"list", "text/plain", "{}", 400},
		{"save", "application/json", `{"path":"private"}`, 400},
		{"save", "application/json", `{} {}`, 400},
		{"save", "application/json", `null`, 400},
		{"check", "application/json", `{"profile":{"ignoreTime":"seconds","valueMasks":{"rules":["private{unknown}"]}}}`, 409},
		{"save", "application/json", `{"name":"private","profile":` + testProfile + `}`, 409},
	} {
		req := httptest.NewRequest("POST", "/api/masks/"+test.action, strings.NewReader(test.body))
		req.Header.Set("Content-Type", test.media)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != test.code || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "private") {
			t.Fatalf("action %s returned %d", test.action, w.Code)
		}
	}
	for _, name := range []string{"", "  ", "A\nB", strings.Repeat("大", 65)} {
		if validMaskName(name) {
			t.Fatal("accepted invalid name")
		}
	}
	if err := os.Symlink(filepath.Join(dir, "source"), filepath.Join(dir, maskFile)); err == nil {
		if _, err := s.handle("list", maskRequest{}); err != errMaskRead {
			t.Fatal("followed profile symlink")
		}
	}
}
