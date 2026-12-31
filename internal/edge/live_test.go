package edge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// This opt-in test only drives its own disposable browser and loopback fixture.
// The independent controller simulates the user adding, refreshing and closing
// tabs while the desktop manager is attached.
func TestLocalEdge(t *testing.T) {
	if os.Getenv("UI_COMPARE_EDGE") != "1" {
		t.Skip("set UI_COMPARE_EDGE=1 for isolated Edge integration test")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, "<title>合成订单</title><p>Local test</p>")
	}))
	defer fixture.Close()
	profile := t.TempDir()
	controller, err := launchProfile(ctx, profile, true)
	if err != nil {
		t.Fatal(err)
	}
	defer disconnect(controller, true)
	port, _ := activePort(filepath.Join(profile, "DevToolsActivePort"))
	m := New()
	defer m.Shutdown()
	do := func(action string, req Request) State {
		t.Helper()
		st, err := m.Do(ctx, action, req)
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return st
	}
	connected := do("connect", Request{Confirmed: true, Port: port})
	if connected.Managed || !connected.Connected || len(connected.Tabs) != 0 {
		t.Fatal("unexpected initial scope")
	}
	spawn := func() string {
		t.Helper()
		var reply struct{ TargetID string }
		if err := controller.call(ctx, "", "Target.createTarget", map[string]string{"url": fixture.URL + "/orders?test-marker=1#detail"}, &reply); err != nil {
			t.Fatal(err)
		}
		return reply.TargetID
	}
	spawn()
	spawn()
	wait := func(check func(State) bool) State {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
			s := do("refresh", Request{})
			if check(s) {
				return s
			}
			time.Sleep(60 * time.Millisecond)
		}
		t.Fatal("timed out waiting for test Edge state")
		return State{}
	}
	ready := func(s State) bool {
		return len(s.Tabs) == 2 && s.Tabs[0].Title == "合成订单" && s.Tabs[1].Title == "合成订单"
	}
	st := wait(ready)
	data, _ := json.Marshal(st)
	if strings.Contains(string(data), "test-marker") || strings.Contains(string(data), "detail") || st.Tabs[0].Origin != fixture.URL {
		t.Fatal("URL escaped local session")
	}
	pair := Pair{st.Tabs[0].Key, st.Tabs[1].Key}
	do("focus", Request{Key: pair.After})
	if do("bind", Request{Pair: pair}).Bound == nil {
		t.Fatal("missing binding")
	}
	// Reload without changing title, URL or target ID.
	d := m.active.bound[0]
	if err := m.active.call(ctx, d.sessionID, "Page.reload", nil, nil); err != nil {
		t.Fatal(err)
	}
	wait(func(s State) bool { return s.Bound == nil && s.Notice != "" })
	st = wait(ready)
	pair = Pair{st.Tabs[0].Key, st.Tabs[1].Key}
	do("bind", Request{Pair: pair})
	secondID := m.active.bound[1].targetID
	if err := controller.call(ctx, "", "Target.closeTarget", map[string]string{"targetId": secondID}, nil); err != nil {
		t.Fatal(err)
	}
	wait(func(s State) bool { return len(s.Tabs) == 1 && s.Bound == nil })
	spawn()
	st = wait(ready)
	if _, err := m.Do(ctx, "bind", Request{Pair: pair}); err == nil {
		t.Fatal("reused key after replacement")
	}
	pair = Pair{st.Tabs[0].Key, st.Tabs[1].Key}
	do("bind", Request{Pair: pair})
	st = do("new", Request{})
	if st.Bound == nil || len(st.Tabs) != 2 || st.Total < 4 {
		t.Fatal("blank tab disrupted binding")
	}
	do("unbind", Request{})
	do("disconnect", Request{})
	if err := controller.call(ctx, "", "Browser.getVersion", nil, nil); err != nil {
		t.Fatal("external Edge was closed")
	}
}

// TestLocalProbe uses two loopback sites so Edge must also expose frames
// outside the main renderer. No network fixture or login is required.
func TestLocalProbe(t *testing.T) {
	if os.Getenv("UI_COMPARE_EDGE") != "1" {
		t.Skip("set UI_COMPARE_EDGE=1 for isolated Edge integration test")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	var fixture *httptest.Server
	unblock := make(chan struct{})
	fixture = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/slow":
			// Edge can eagerly load lazy frames on some hosts. Keep the
			// navigation uncommitted even when the request has started.
			select {
			case <-unblock:
			case <-r.Context().Done():
			}
		case "/cross":
			fmt.Fprintf(w, `<div style="width:100px;height:50px;overflow:auto"><p style="height:280px">cross-content</p></div>
				<iframe src="%s/inner"></iframe>`, fixture.URL)
		case "/inner":
			fmt.Fprint(w, `<p>inner-content</p>`)
		case "/before":
			fmt.Fprintf(w, `<!doctype html><title>loading</title>
				<script>window.onload=()=>document.title='probe A'</script>
				<div aria-label="sensitive-label" style="width:220px;height:120px;overflow:auto">
				<div style="width:450px;height:350px">sensitive-text</div></div>
				<iframe srcdoc="<iframe src='/inner'></iframe>"></iframe>
				<div style="opacity:0"><iframe srcdoc="<iframe src='/inner'></iframe>"></iframe></div>
				<iframe></iframe>
				<iframe id="dynamic" style="position:absolute;top:4000px"></iframe>
				<script>document.getElementById('dynamic').contentDocument.body.innerHTML='<input type=password>'</script>
				<iframe src="%s/cross?private-marker=1#section"></iframe>
				<iframe src="data:text/html,private-inline"></iframe>
				<iframe id="reveal" style="display:none" src="%s/cross"></iframe>
				`, strings.Replace(fixture.URL, "127.0.0.1", "localhost", 1), strings.Replace(fixture.URL, "127.0.0.1", "localhost", 1))
		case "/after":
			fmt.Fprint(w, `<!doctype html><title>loading</title>
				<div id="host"></div>
				<script>window.onload=()=>document.title='probe B'
				document.getElementById('host').attachShadow({mode:'open'}).innerHTML='<iframe src="/inner"></iframe>'</script>`)
		}
	}))
	defer fixture.Close()
	defer close(unblock)
	p, err := launchProfile(ctx, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	m := New()
	defer m.Shutdown()
	m.active, err = start(ctx, p, true)
	if err != nil {
		disconnect(p, true)
		t.Fatal(err)
	}
	do := func(action string, req Request) State {
		t.Helper()
		st, err := m.Do(ctx, action, req)
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return st
	}
	for _, path := range []string{"/before", "/after"} {
		if err := p.call(ctx, "", "Target.createTarget", map[string]string{"url": fixture.URL + path}, nil); err != nil {
			t.Fatal(err)
		}
	}
	var pair Pair
	for i := 0; i < 80; i++ {
		st := do("refresh", Request{})
		for _, tab := range st.Tabs {
			if tab.Title == "probe A" {
				pair.Before = tab.Key
			}
			if tab.Title == "probe B" {
				pair.After = tab.Key
			}
		}
		if pair.Before != "" && pair.After != "" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	req := Request{Pair: pair}
	do("bind", req)
	st := do("probe", req)
	check := func(report *Probe, pending, read int) {
		t.Helper()
		if report == nil || report.Before.Display == nil || report.After.Display == nil {
			t.Fatal("missing probe result")
		}
		data, _ := json.Marshal(report)
		for _, marker := range []string{"sensitive", "private", "section", "inner-content", "cross-content", "/inner", "/cross", "sessionId", "frameId", "loaderId"} {
			if strings.Contains(string(data), marker) {
				t.Fatal("report disclosed page data")
			}
		}
		counts := map[string]int{}
		var passwords, regions, nested int
		for _, row := range report.Before.Frames {
			counts[row.Status]++
			if row.Password {
				passwords++
			}
			if row.Depth == 2 {
				nested++
			}
			for _, reg := range row.Regions {
				if reg.Kind == "element" {
					regions++
				}
			}
		}
		if counts["hidden"] != 2 || counts["empty"] != 1 || counts["approval"] != pending || counts["unavailable"] > 0 ||
			counts["blocked"] > 0 || passwords != 1 || nested != read || regions != read ||
			len(report.After.Frames) != 2 || report.After.Frames[1].Status != "ok" {
			t.Fatalf("unexpected probe counts %v passwords %d nested %d regions %d after %d", counts, passwords, nested, regions, len(report.After.Frames))
		}
	}
	check(st.Probe, 2, 1)
	approve := Request{Pair: pair, Key: st.Probe.Token, Confirmed: true}
	if approve.Key == "" {
		t.Fatal("missing approval challenge")
	}
	st = do("probe", approve)
	check(st.Probe, 0, 2)
	if st.Probe.Token != "" {
		t.Fatal("approval persisted")
	}
	if _, err := m.Do(ctx, "probe", approve); err == nil {
		t.Fatal("replayed approval")
	}
	st = do("probe", req)
	check(st.Probe, 2, 1)
	if do("status", Request{}).Probe == nil {
		t.Fatal("polling erased a stable result")
	}
	d := m.active.bound[0]
	changeFixture := func(expression string) {
		t.Helper()
		if err := p.call(ctx, d.sessionID, "Runtime.evaluate", map[string]string{"expression": expression}, nil); err != nil {
			t.Fatal(err)
		}
	}
	// CSS alone can reveal a second frame from the very same extra origin.
	// It was hidden during the first confirmation, so it needs its own grant.
	approve.Key = st.Probe.Token
	changeFixture("document.getElementById('reveal').style.display='block'")
	st = do("probe", approve)
	var waiting int
	for _, row := range st.Probe.Before.Frames {
		if row.Status == "approval" {
			waiting++
		}
	}
	if waiting != 1 || st.Probe.Token == "" {
		t.Fatal("implicitly approved a newly visible frame")
	}
	approve.Key = st.Probe.Token
	changeFixture("document.querySelector('iframe').remove()")
	st = do("status", Request{})
	if st.Bound == nil || st.Probe != nil {
		t.Fatal("child change did not invalidate only the probe")
	}
	if _, err := m.Do(ctx, "probe", Request{Pair: pair, Key: approve.Key, Confirmed: true}); err == nil {
		t.Fatal("stale approval accepted")
	}
	changeFixture(`document.body.insertAdjacentHTML('beforeend',
		'<iframe loading="lazy" style="position:absolute;top:100000px" src="/slow"></iframe>')`)
	st = do("probe", req)
	var lazy bool
	for _, row := range st.Probe.Before.Frames {
		if row.Status == "loading" && strings.Contains(row.Reason, "延迟加载") {
			lazy = true
		}
	}
	if !lazy {
		t.Fatal("offscreen lazy frame not marked as loading")
	}
	if do("unbind", Request{}).Probe != nil {
		t.Fatal("probe survived unbind")
	}
}
