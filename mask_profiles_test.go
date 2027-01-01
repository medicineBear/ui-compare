package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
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
	for _, bad := range []string{"broken", "null", "[]", `{"A":null}`, `{"A":` + testProfile + `,"A":` + testProfile + `}`, `{"bad":{"ignoreTime":"off","valueMasks":{"rules":null}}}`, `{"A":{"ignoreTime":"all","valueMasks":{}}}`, `{"A":{"ignoreTime":"seconds","valueMasks":{"unknown":true}}}`, `{"A":{"ignoreTime":"off","valueMasks":{"rules":["{编号}"]}}}`} {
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
