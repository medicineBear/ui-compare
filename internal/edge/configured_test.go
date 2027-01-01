package edge

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ui-compare/internal/capture"
)

func TestConfiguredFrameApproval(t *testing.T) {
	p := &Probe{After: PageInfo{Frames: []FrameInfo{{Status: "approval", Source: "https://frame.test"}}}}
	for _, allow := range [][]string{nil, {"https://frame.test.invalid"}, {"https://frame.test:444"}} {
		if _, err := approvedSources(p, allow); err == nil {
			t.Fatal("allowed unknown source")
		}
	}
	if sources, err := approvedSources(p, []string{"https://frame.test"}); err != nil || len(sources) != 1 {
		t.Fatal("missing grant prompt", err)
	}
	p.After.Frames[0].Source = ""
	if _, err := approvedSources(p, []string{""}); err == nil {
		t.Fatal("allowed opaque frame")
	}
}

// Both targets have the same title, URL and origin. Only the controller
// knows the temporary profile's port. The CLI session must detach on exit.
func TestLocalConfiguredExternal(t *testing.T) {
	if os.Getenv("UI_COMPARE_EDGE") != "1" {
		t.Skip("requires isolated local Edge")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<!doctype html><title>secret-title</title><h3>synthetic</h3>")
	}))
	defer site.Close()
	url := site.URL + "/?secret=yes#private"
	cfg := &capture.Config{Scenario: "test", Before: url, After: url, Timeout: 30}
	profile := t.TempDir()
	p, err := launchProfile(ctx, profile, true)
	if err != nil {
		t.Fatal(err)
	}
	defer disconnect(p, true)
	for range 2 {
		if err = p.call(ctx, "", "Target.createTarget", map[string]string{"url": url}, nil); err != nil {
			t.Fatal(err)
		}
	}
	port, _ := activePort(filepath.Join(profile, "DevToolsActivePort"))
	if port == 0 {
		t.Fatal("no local port")
	}
	time.Sleep(500 * time.Millisecond)
	for _, trial := range []struct {
		answers []string
		success bool
	}{
		{[]string{"y", "n", "n"}, false},
		{[]string{"y", "y", "y", "YES"}, true},
	} {
		index := 0
		m, a, err := StartConfigured(ctx, cfg, port, func(prompt string) (string, error) {
			if index >= len(trial.answers) || strings.Contains(prompt, "secret") || strings.Contains(prompt, "private") {
				t.Fatal("unexpected prompt")
			}
			index++
			return trial.answers[index-1], nil
		})
		if index != len(trial.answers) {
			t.Fatal("missing explicit confirmation", err)
		}
		if !trial.success {
			if m != nil || err != errBinding {
				t.Fatal("rejected candidate bound", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		defer m.Shutdown()
		if !a.Confirmed || a.Before == a.After || m.active.state.Managed {
			t.Fatal("bad binding")
		}
		if err = m.Discover(ctx, a, cfg, t.TempDir(), nil); err != nil {
			t.Fatal(err)
		}
		m.Shutdown()
	}
	var reply struct{ TargetInfos []target }
	if err = p.call(ctx, "", "Target.getTargets", nil, &reply); err != nil {
		t.Fatal("external instance closed")
	}
	count := 0
	for _, page := range reply.TargetInfos {
		if page.URL == url {
			count++
		}
	}
	if count != 2 {
		t.Fatal("external pages changed")
	}
}
