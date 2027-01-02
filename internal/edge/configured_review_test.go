package edge

import (
	"context"
	"errors"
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

func isolatedPair(t *testing.T) *Manager {
	t.Helper()
	if os.Getenv("UI_COMPARE_EDGE") != "1" {
		t.Skip("requires isolated local Edge")
	}
	t.Chdir(t.TempDir())
	m, err := launchPair(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	return m
}

func TestLocalConfiguredPasswordAlternates(t *testing.T) {
	for _, choice := range []string{"accept", "reject", "originalOnly"} {
		t.Run(choice, func(t *testing.T) {
			m := isolatedPair(t)
			s := m.active
			ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
			defer cancel()
			site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, "<!doctype html><title>same</title>")
				if r.URL.RawQuery == "" {
					fmt.Fprint(w, "<input type=password>")
				}
			}))
			defer site.Close()
			cfg := &capture.Config{Before: site.URL + "/", After: site.URL + "/", Timeout: 20}
			blocked, asked := 0, 0
			a, err := m.prepareConfig(ctx, cfg, func(prompt string) (string, error) {
				switch {
				case strings.Contains(prompt, "人工登录"):
					if choice != "originalOnly" {
						for _, p := range []*protocol{s.protocol, s.profiles.after.protocol} {
							if err := p.call(ctx, "", "Target.createTarget", map[string]string{"url": site.URL + "/?ready"}, nil); err != nil {
								return "", err
							}
						}
					}
					time.Sleep(450 * time.Millisecond)
					return "", nil
				case strings.Contains(prompt, "密码框"):
					blocked++
					if blocked > 1 {
						return "", context.Canceled
					}
					return "", nil
				case strings.Contains(prompt, "确认绑定"):
					asked++
					if choice == "reject" {
						return "n", nil
					}
					return "y", nil
				case strings.Contains(prompt, "YES"):
					if asked != 2 || choice != "accept" {
						t.Fatal("unexpected final prompt")
					}
					return "YES", nil
				}
				t.Fatal("unexpected prompt", prompt)
				return "", context.Canceled
			})
			if choice == "accept" {
				if err != nil || !a.Confirmed || asked != 2 {
					t.Fatal("unable to choose both new pages", err)
				}
				for _, d := range s.bound {
					if !strings.HasSuffix(d.address, "?ready") {
						t.Fatal("password page bound")
					}
				}
			} else if a.Confirmed || err == nil || choice == "reject" && asked == 0 || choice == "originalOnly" && blocked != 2 {
				t.Fatal("missing refusal or password check", err)
			}
		})
	}
}

func TestLocalConfiguredExternalInterrupt(t *testing.T) {
	if os.Getenv("UI_COMPARE_EDGE") != "1" {
		t.Skip("requires isolated local Edge")
	}
	t.Chdir(t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	p, err := launchProfile(ctx, t.TempDir(), true, "--force-device-scale-factor=2")
	if err != nil {
		t.Fatal(err)
	}
	defer disconnect(p, true)
	controller, err := start(ctx, p, true)
	if err != nil {
		t.Fatal(err)
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><title>synthetic</title>`)
	}))
	defer site.Close()
	url := site.URL + "/"
	var ids, sids [2]string
	for i := range 2 {
		var created struct{ TargetID string }
		if err := p.call(ctx, "", "Target.createTarget", map[string]string{"url": url}, &created); err != nil {
			t.Fatal(err)
		}
		ids[i] = created.TargetID
		sids[i], err = controller.attachTarget(ctx, ids[i])
		if err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(350 * time.Millisecond)
	eval := func(sid, script string, result any) {
		t.Helper()
		if err := p.jsValue(ctx, sid, "Runtime.evaluate", map[string]any{"expression": script}, result); err != nil {
			t.Fatal(err)
		}
	}
	for _, sid := range sids {
		var ok bool
		eval(sid, `(sessionStorage.keep="yes",devicePixelRatio===2)`, &ok)
		if !ok {
			t.Fatal("expected external high-DPI browser")
		}
	}
	task, stop := context.WithCancel(ctx)
	defer stop()
	asked := 0
	m, a, err := StartConfigured(task, &capture.Config{Before: url, After: url}, p.port, func(prompt string) (string, error) {
		asked++
		if asked == 3 {
			for _, sid := range sids {
				eval(sid, `(setTimeout(()=>{const t=Date.now();while(Date.now()-t<1600){}},20),true)`, new(bool))
			}
			time.Sleep(100 * time.Millisecond)
			time.AfterFunc(120*time.Millisecond, stop)
		}
		return "y", nil
	})
	if m != nil {
		m.Shutdown()
	}
	if asked != 3 || a.Confirmed || err == nil || task.Err() != context.Canceled {
		t.Fatal("did not interrupt binding")
	}
	if err = controller.refresh(ctx); err != nil {
		t.Fatal("closed external browser", err)
	}
	for i, sid := range sids {
		var ok bool
		eval(sid, `sessionStorage.keep==="yes"&&devicePixelRatio===2`, &ok)
		if !ok || controller.pages[ids[i]].address != url {
			t.Fatal("external session modified")
		}
	}
}

func TestLocalConfiguredLostWire(t *testing.T) {
	m := isolatedPair(t)
	browsers := []*protocol{m.active.protocol, m.active.profiles.after.protocol}
	for _, p := range browsers {
		p.close()
	}
	m.Shutdown()
	for _, p := range browsers {
		select {
		case <-p.exited:
		default:
			t.Fatal("lost wire left owned browser running")
		}
	}
}

func TestLocalConfiguredInterrupt(t *testing.T) {
	m := isolatedPair(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	busy := make(chan struct{}, 2)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/busy" {
			select {
			case busy <- struct{}{}:
			default:
			}
			return
		}
		fmt.Fprint(w, `<!doctype html><script>setTimeout(()=>{fetch("/busy");const start=Date.now();while(Date.now()-start<2600){}},200)</script>`)
	}))
	defer site.Close()
	cfg := &capture.Config{Before: site.URL + "/", After: site.URL + "/", Timeout: 20}
	browsers := []*protocol{m.active.protocol, m.active.profiles.after.protocol}
	for _, side := range sides {
		if err := os.WriteFile(filepath.Join(".profiles", side, "keep"), []byte("synthetic"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	_, err := m.prepareConfig(ctx, cfg, func(prompt string) (string, error) {
		if !strings.Contains(prompt, "人工登录") {
			t.Fatal("command did not block during CDP request")
		}
		for range 2 {
			select {
			case <-busy:
			case <-time.After(5 * time.Second):
				t.Fatal("busy fixture did not start")
			}
		}
		time.AfterFunc(150*time.Millisecond, cancel)
		return "", nil
	})
	m.Shutdown()
	if !errors.Is(ctx.Err(), context.Canceled) || err == nil {
		t.Fatal("expected cancellation", err)
	}
	for i, p := range browsers {
		select {
		case <-p.exited:
		default:
			t.Error("managed process survived interrupt", sides[i])
			// Clean up only the retained test child on a regression.
			_ = p.process.Kill()
		}
		if data, err := os.ReadFile(filepath.Join(".profiles", sides[i], "keep")); err != nil || string(data) != "synthetic" {
			t.Fatal("profile data removed")
		}
	}
	if !t.Failed() {
		reopened, err := launchPair(t.Context(), true)
		if err != nil {
			t.Fatal("cannot reopen interrupted profile", err)
		}
		reopened.Shutdown()
	}
}
