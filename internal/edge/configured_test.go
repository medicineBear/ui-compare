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

// Simulate an SSO landing page. Recovery must reuse each original tab and
// retain its sessionStorage. Profile cookies must remain isolated by side.
func TestLocalConfiguredLogin(t *testing.T) {
	if os.Getenv("UI_COMPARE_EDGE") != "1" {
		t.Skip("requires isolated local Edge")
	}
	t.Chdir(t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	landed := make(chan struct{}, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/before", "/after":
			fmt.Fprint(w, `<!doctype html><h3>test</h3><script>
			if (!sessionStorage.getItem("returning")){
				sessionStorage.setItem("returning","1");
				document.cookie="side="+location.pathname.slice(1)+"; Path=/";
				location.replace("/home")
			}
			</script>`)
		case "/home":
			select {
			case landed <- struct{}{}:
			default:
			}
			fmt.Fprint(w, "<!doctype html><h3>home</h3>")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	m, err := launchPair(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown()
	cfg := &capture.Config{Before: server.URL + "/before", After: server.URL + "/after", Timeout: 30, Scenario: "local"}
	step := 0
	a, err := m.prepareConfig(ctx, cfg, func(prompt string) (string, error) {
		step++
		if step == 1 {
			for range 2 {
				select {
				case <-landed:
				case <-ctx.Done():
					return "", ctx.Err()
				}
			}
			time.Sleep(200 * time.Millisecond)
			return "", nil
		}
		if step != 2 || !strings.Contains(prompt, "YES") {
			t.Fatal("unexpected login step", prompt)
		}
		return "YES", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = m.withLive(ctx, a, 20*time.Second, func(r *liveRun) error {
		for i, page := range r.pages {
			if page.tab.targetID != m.active.profiles.original[i] {
				t.Fatal("SSO recovery replaced original tab")
			}
			var ok bool
			if err := page.doc.eval(`sessionStorage.getItem("returning")==="1"&&document.cookie==="side="+location.pathname.slice(1)`, &ok); err != nil || !ok {
				t.Fatal("sessionStorage lost or cookies shared", err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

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
