package edge

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestClassifyFrame(t *testing.T) {
	const main = "https://example.test"
	const other = "https://other.test:8443"
	for _, tc := range []struct {
		url, security  string
		host           host
		status, source string
	}{
		{main + "/orders?private=example", main, host{}, "", main},
		{main + "/private", "://", host{}, "approval", main},
		{other + "/private", other, host{}, "approval", other},
		{other + "/private", main, host{}, "blocked", ""},
		{"blob:" + main + "/private", main, host{}, "", main},
		{"blob:" + other + "/private", other, host{}, "approval", other},
		{"blob:null/private", "://", host{}, "approval", ""},
		{"data:text/html,private", "://", host{}, "approval", ""},
		{"about:blank?private#test", main, host{}, "", main},
		{"about:blank", main, host{HasSrc: true, Lazy: true}, "loading", ""},
		{"about:blank", main, host{Srcdoc: true}, "loading", ""},
		{"about:blank", main, host{HasSrc: true, BlankSrc: true}, "", main},
		{"about:srcdoc#private", main, host{Srcdoc: true}, "", main},
		{"about:srcdoc", "://", host{Srcdoc: true}, "approval", ""},
		{"", main, host{}, "loading", ""},
		{"chrome-error://chromewebdata/", "", host{}, "blocked", ""},
		{"https://user:private@example.test/", main, host{}, "blocked", ""},
		{"file:///private", "", host{}, "blocked", ""},
		{"edge-extension://private", "", host{}, "blocked", ""},
		{"", "", host{Hidden: true}, "hidden", ""},
	} {
		row := classify(frame{URL: tc.url, LoaderID: "doc", SecurityOrigin: tc.security}, tc.host, main, main)
		data, _ := json.Marshal(row)
		if row.Status != tc.status || row.Source != tc.source || strings.Contains(string(data), "private") {
			t.Errorf("classification %s got %s, want %s", tc.url, row.Status, tc.status)
		}
	}
}

type fakeProbe struct {
	childWorlds, childReads, version atomic.Int32
	change, pause                    atomic.Bool
	started, resume                  chan struct{}
	noChild                          bool
	displays                         map[string]Display
}

func (p *fakeProbe) tree(sid, address string) frameTree {
	root := frameTree{Frame: frame{ID: sid, URL: address, LoaderID: "doc", SecurityOrigin: "https://same.test"}}
	if sid == "session-A" && !p.noChild {
		root.ChildFrames = []frameTree{{Frame: frame{
			ID: "child", ParentID: sid, URL: "https://extra.test/private?secret=value",
			LoaderID: fmt.Sprint(p.version.Load()), SecurityOrigin: "https://extra.test",
		}}}
	}
	return root
}

func (p *fakeProbe) evaluate(sid string, world int) summary {
	if p.pause.Swap(false) {
		close(p.started)
		<-p.resume
	}
	if world == 2 {
		p.childReads.Add(1)
	}
	if sid == "session-B" && p.change.Load() {
		p.version.Add(1)
	}
	d := Display{Width: 800, Height: 600, DPR: 1, Scale: 1}
	if p.displays != nil {
		if v, ok := p.displays[sid]; ok {
			d = v
		}
	}
	s := summary{Ready: true, Display: d}
	if sid == "session-A" && world == 1 && !p.noChild {
		s.Hosts = 1
	}
	return s
}

func testProbe(t *testing.T, p *fakeProbe) (*Manager, Request) {
	t.Helper()
	f := &fakeBrowser{probe: p}
	server := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(server.Close)
	m := New()
	t.Cleanup(m.Shutdown)
	st, err := m.Do(t.Context(), "connect", Request{Confirmed: true, Port: server.Listener.Addr().(*net.TCPAddr).Port})
	if err != nil {
		t.Fatal(err)
	}
	req := Request{Pair: Pair{st.Tabs[0].Key, st.Tabs[1].Key}}
	if _, err = m.Do(t.Context(), "probe", req); err == nil {
		t.Fatal("probed without binding")
	}
	if _, err = m.Do(t.Context(), "bind", req); err != nil {
		t.Fatal(err)
	}
	return m, req
}

func TestProbePermissions(t *testing.T) {
	p := &fakeProbe{}
	m, req := testProbe(t, p)
	if _, err := m.Do(t.Context(), "probe", Request{Pair: Pair{req.After, req.Before}}); err == nil {
		t.Fatal("accepted reversed pair")
	}
	run := func(in Request) *Probe {
		t.Helper()
		st, err := m.Do(t.Context(), "probe", in)
		if err != nil || st.Probe == nil {
			t.Fatalf("missing result: %v", err)
		}
		return st.Probe
	}
	result := run(req)
	if result.Token == "" || result.Before.Frames[1].Status != "approval" || p.childWorlds.Load() != 0 {
		t.Fatal("unapproved child accessed")
	}
	data, _ := json.Marshal(result)
	for _, marker := range []string{"private", "secret", "session-A", "loaderId", "child"} {
		if strings.Contains(string(data), marker) {
			t.Fatal("private fields in result")
		}
	}
	for _, bad := range []Request{{Pair: req.Pair, Key: result.Token}, {Pair: req.Pair, Confirmed: true}, {Pair: req.Pair, Key: "forged", Confirmed: true}} {
		if _, err := m.Do(t.Context(), "probe", bad); err == nil {
			t.Fatal("confirmation bypass")
		}
	}
	// Same URL and target, new loader. The prior approval must not follow it.
	p.version.Add(1)
	next := run(Request{Pair: req.Pair, Key: result.Token, Confirmed: true})
	if next.Token == "" || next.Token == result.Token || p.childWorlds.Load() != 0 {
		t.Fatal("approval carried over to replacement")
	}
	ok := run(Request{Pair: req.Pair, Key: next.Token, Confirmed: true})
	if ok.Token != "" || ok.Before.Frames[1].Status != "ok" || p.childReads.Load() != 1 {
		t.Fatal("approved child missing")
	}
	p.change.Store(true)
	st, err := m.Do(t.Context(), "probe", req)
	if err != errFrameChange || st.Bound == nil || st.Probe != nil {
		t.Fatal("published a mixed frame tree")
	}
}

func TestCancelProbeKeepsBinding(t *testing.T) {
	p := &fakeProbe{started: make(chan struct{}), resume: make(chan struct{})}
	m, req := testProbe(t, p)
	p.pause.Store(true)
	done := make(chan error, 1)
	go func() {
		_, err := m.Do(t.Context(), "probe", req)
		done <- err
	}()
	select {
	case <-p.started:
	case <-time.After(2 * time.Second):
		close(p.resume)
		t.Fatal("probe did not start")
	}
	m.Cancel()
	close(p.resume)
	if err := <-done; err == nil || err.Error() != "已取消探测" {
		t.Fatalf("cancel returned %v", err)
	}
	st, err := m.Do(t.Context(), "status", Request{})
	if err != nil || st.Probe != nil || st.Bound == nil || *st.Bound != req.Pair {
		t.Fatal("lost binding on cancellation")
	}
}
