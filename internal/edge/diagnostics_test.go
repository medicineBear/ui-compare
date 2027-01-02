package edge

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"ui-compare/internal/comparison"
)

func readBytes(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestCaptureDiagnosticsSummary(t *testing.T) {
	snap := &comparison.CaptureSnapshot{
		Side:   "before",
		Errors: []string{"grid 采集失败，请检查锚点、可见性和容器变换"},
		Regions: map[string]*comparison.CaptureRegion{
			"drift": {Attempts: json.RawMessage(`[{"reason":"滚动期间内容尺寸或容器边界变化"},{"reason":"完成"}]`), Selected: 2},
			"clean": {Attempts: json.RawMessage(`[{"reason":"完成"}]`), Selected: 1},
			"empty": {},
		},
	}
	diag := captureDiagnostics(snap)
	if len(diag) != 1 {
		t.Fatalf("unexpected diagnostics %#v", diag)
	}
	item, ok := diag["drift"].(map[string]any)
	if !ok || item["selectedAttempt"] != 2 {
		t.Fatalf("missing drift summary %#v", diag)
	}
	var attempts []struct {
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(item["attempts"].(json.RawMessage), &attempts); err != nil || len(attempts) != 2 || attempts[0].Reason != "滚动期间内容尺寸或容器边界变化" {
		t.Fatalf("unexpected attempts %#v", item)
	}
}

func TestSaveAbortRecords(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "before"), 0700); err != nil {
		t.Fatal(err)
	}
	snap := &comparison.CaptureSnapshot{
		Side:   "before",
		Errors: []string{"grid 采集失败，请检查锚点、可见性和容器变换"},
		Regions: map[string]*comparison.CaptureRegion{
			"drift": {Attempts: json.RawMessage(`[{"reason":"拼接冲突"},{"reason":"完成"}]`), Selected: 2},
		},
	}
	c := &collection{}
	c.saveAbortRecords(dir, snap)

	var errors []string
	if err := json.Unmarshal(readBytes(t, filepath.Join(dir, "before", "errors.json")), &errors); err != nil || len(errors) != 1 || errors[0] != "grid 采集失败，请检查锚点、可见性和容器变换" {
		t.Fatalf("unexpected errors.json %v %v", errors, err)
	}
	var diag map[string]any
	if err := json.Unmarshal(readBytes(t, filepath.Join(dir, "before", "capture-diagnostics.json")), &diag); err != nil || diag["drift"] == nil {
		t.Fatalf("unexpected capture-diagnostics.json %v %v", diag, err)
	}

	// A clean abort with no errors or retries writes nothing.
	dir2 := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir2, "before"), 0700); err != nil {
		t.Fatal(err)
	}
	clean := &comparison.CaptureSnapshot{Side: "before", Errors: []string{}, Regions: map[string]*comparison.CaptureRegion{}}
	c.saveAbortRecords(dir2, clean)
	if _, err := os.Stat(filepath.Join(dir2, "before", "errors.json")); !os.IsNotExist(err) {
		t.Fatal("unexpected errors.json for clean abort")
	}
	if _, err := os.Stat(filepath.Join(dir2, "before", "capture-diagnostics.json")); !os.IsNotExist(err) {
		t.Fatal("unexpected capture-diagnostics.json for clean abort")
	}
}

func statsTab(id, url string) target {
	return target{TargetID: id, Type: "page", BrowserContextID: "dedicated", Title: "订单", URL: url}
}

func TestTabMonitorStats(t *testing.T) {
	s := &session{scope: "dedicated", scopes: map[string]bool{"dedicated": true}}
	const url = "https://orders.test/list"
	a, b, c := statsTab("A", url), statsTab("B", url), statsTab("C", url)

	check := func(want TabStats) {
		t.Helper()
		if got := s.state.Stats; got != want {
			t.Fatalf("stats = %#v, want %#v", got, want)
		}
	}

	s.list([]target{a, b})
	if s.state.Total != 2 {
		t.Fatalf("total = %d", s.state.Total)
	}
	check(TabStats{Opened: 2})

	s.list([]target{a, b, c})
	check(TabStats{Opened: 3})

	// Closing a page that was previously enumerated increments the closed count.
	s.list([]target{a, b})
	check(TabStats{Opened: 3, Closed: 1})

	// A same-title page navigating to a new address counts one navigation.
	b2 := statsTab("B", url+"?page=2")
	s.list([]target{a, b2})
	check(TabStats{Opened: 3, Closed: 1, Navigated: 1})

	// Re-enumerating the same address is not a navigation (reloads are detected
	// through the loader identity, not the address).
	s.list([]target{a, b2})
	check(TabStats{Opened: 3, Closed: 1, Navigated: 1})

	// A page seen only through a target event, before the next enumeration,
	// counts as event backfill.
	s.observe("", "Target.targetCreated", json.RawMessage(`{"targetInfo":{"targetId":"D","type":"page","browserContextId":"dedicated"}}`))
	s.list([]target{a, b2})
	check(TabStats{Recovered: 1, Opened: 4, Closed: 1, Navigated: 1})

	// Destroying that event-only page clears the backfill and counts a close.
	s.observe("", "Target.targetDestroyed", json.RawMessage(`{"targetId":"D"}`))
	s.list([]target{a, b2})
	check(TabStats{Opened: 4, Closed: 2, Navigated: 1})

	// The stats serialize to exactly the four counters: no address, title or
	// CDP identity rides along.
	data, _ := json.Marshal(s.state.Stats)
	if string(data) != `{"recovered":0,"opened":4,"closed":2,"navigated":1}` {
		t.Fatalf("unexpected stats json %s", data)
	}
}

func recheckManager(t *testing.T, before, after Display, display func(string) Display) (*Manager, Request) {
	t.Helper()
	f := &fakeBrowser{
		probe:   &fakeProbe{noChild: true, displays: map[string]Display{"session-A": before, "session-B": after}},
		display: display,
	}
	server := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(server.Close)
	m := New()
	t.Cleanup(m.Shutdown)
	st, err := m.Do(t.Context(), "connect", Request{Confirmed: true, Port: server.Listener.Addr().(*net.TCPAddr).Port})
	if err != nil {
		t.Fatal(err)
	}
	req := Request{Pair: Pair{st.Tabs[0].Key, st.Tabs[1].Key}}
	if _, err = m.Do(t.Context(), "bind", req); err != nil {
		t.Fatal(err)
	}
	return m, req
}

func TestRecheckDisplayRecovers(t *testing.T) {
	base := Display{Width: 800, Height: 600, DPR: 1, Scale: 1}
	stale := Display{Width: 1024, Height: 600, DPR: 1, Scale: 1}
	// The summary reports the background tab's stale viewport, but re-measuring
	// after focusing returns the shared foreground viewport.
	m, req := recheckManager(t, base, stale, func(string) Display { return base })
	st, err := m.Do(t.Context(), "probe", req)
	if err != nil {
		t.Fatal(err)
	}
	if st.Probe == nil || st.Probe.Blocked != "" || st.Probe.Review == "" {
		t.Fatalf("transient display mismatch not recovered: %#v", st.Probe)
	}
	if st.Probe.Before.Display == nil || st.Probe.After.Display == nil ||
		*st.Probe.Before.Display != *st.Probe.After.Display || *st.Probe.Before.Display != base {
		t.Fatalf("recovered display wrong: before %#v after %#v", st.Probe.Before.Display, st.Probe.After.Display)
	}
}

func TestRecheckDisplayPersists(t *testing.T) {
	base := Display{Width: 800, Height: 600, DPR: 1, Scale: 1}
	stale := Display{Width: 1024, Height: 600, DPR: 1, Scale: 1}
	// The stale viewport survives focusing, so the probe stays blocked with the
	// original display message.
	m, req := recheckManager(t, base, stale, func(sid string) Display {
		if sid == "session-B" {
			return stale
		}
		return base
	})
	st, err := m.Do(t.Context(), "probe", req)
	if err != nil {
		t.Fatal(err)
	}
	if st.Probe == nil || st.Probe.Blocked == "" || st.Probe.Review != "" {
		t.Fatalf("persistent display mismatch not blocked: %#v", st.Probe)
	}
	if st.Probe.Blocked != errDisplay.Error() {
		t.Fatalf("blocked message %q, want %q", st.Probe.Blocked, errDisplay.Error())
	}
}
