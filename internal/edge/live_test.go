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
