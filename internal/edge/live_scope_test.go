package edge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// A controller and fresh profile used only for synthetic local tests. The HTTP
// fixture never sees browser profile data, and no business systems are opened.
func localPair(t *testing.T, serve func(http.ResponseWriter, *http.Request, string)) (*Manager, Access) {
	t.Helper()
	if os.Getenv("UI_COMPARE_EDGE") != "1" {
		t.Skip("set UI_COMPARE_EDGE=1 for isolated Edge integration test")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		serve(w, r, "http://"+strings.Replace(r.Host, "127.0.0.1", "localhost", 1))
	}))
	t.Cleanup(fixture.Close)
	p, err := launchProfile(ctx, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	m := New()
	t.Cleanup(m.Shutdown)
	m.active, err = start(ctx, p, true)
	if err != nil {
		disconnect(p, true)
		t.Fatal(err)
	}
	for _, side := range []string{"before", "after"} {
		if err := p.call(ctx, "", "Target.createTarget", map[string]string{"url": fixture.URL + "/" + side}, nil); err != nil {
			t.Fatal(err)
		}
	}
	var pair Pair
	for i := 0; i < 120; i++ {
		st, err := m.Do(ctx, "refresh", Request{})
		if err != nil {
			t.Fatal(err)
		}
		for _, tab := range st.Tabs {
			switch tab.Title {
			case "before":
				pair.Before = tab.Key
			case "after":
				pair.After = tab.Key
			}
		}
		if pair.Before != "" && pair.After != "" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	req := Request{Pair: pair}
	if _, err = m.Do(ctx, "bind", req); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		st, err := m.Do(ctx, "probe", req)
		if err == nil && st.Probe != nil {
			if st.Probe.Review != "" {
				return m, Access{Pair: pair, Review: st.Probe.Review, Confirmed: true}
			}
			req.Key = st.Probe.Token
			req.Confirmed = req.Key != ""
		} else {
			req = Request{Pair: pair}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("fixture not ready for capture")
	return nil, Access{}
}

func TestLocalScope(t *testing.T) {
	m, a := localPair(t, func(w http.ResponseWriter, req *http.Request, other string) {
		if req.URL.Path == "/inner" {
			w.Write([]byte("<p>test</p>"))
			return
		}
		w.Write([]byte(`<!doctype html><title>` + req.URL.Path[1:] + `</title>
			<iframe src="` + other + `/inner"></iframe><iframe></iframe><iframe hidden></iframe>`))
	})
	run := func(a Access, fn func(*liveRun) error) error { return m.withLive(t.Context(), a, time.Minute, fn) }
	bad := a
	bad.Confirmed = false
	if err := run(bad, func(*liveRun) error { t.Fatal("bypassed confirmation"); return nil }); err != errReview {
		t.Fatal(err)
	}
	if err := run(a, func(r *liveRun) error {
		for _, page := range r.pages {
			if len(page.frames) != 4 || len(page.skipped) != 2 {
				t.Fatal("missing reviewed frames")
			}
			if err := r.guard(); err != nil {
				return err
			}
		}
		var ok bool
		if err := r.pages[0].doc.eval(`(document.querySelector('[hidden]').hidden=false,true)`, &ok); err != nil {
			return err
		}
		return r.guard()
	}); err != errFrameChange {
		t.Fatalf("newly visible frame accepted: %v", err)
	}
	if err := run(a, func(*liveRun) error { t.Fatal("stale authorization"); return nil }); err != errReview {
		t.Fatal(err)
	}
}
