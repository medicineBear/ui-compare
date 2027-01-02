package edge

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestTargetScopeAndIdentity(t *testing.T) {
	s := session{scope: "dedicated"}
	first := target{TargetID: "raw-target-A", Type: "page", BrowserContextID: s.scope, Title: " 客户\n 订单 ", URL: "https://ORDERS.test:443/private?ticket=hidden#token"}
	second := first
	second.TargetID = "raw-target-B"
	input := []target{first, second}
	for i, raw := range []string{"about:blank", "edge://newtab/", "chrome-error://error", "file:///sensitive", "https://user:pass@orders.test/", "http://no.test:65536/"} {
		x := first
		x.TargetID = fmt.Sprint(i)
		x.URL = raw
		input = append(input, x)
	}
	foreign, worker, pre := first, first, first
	foreign.BrowserContextID = "other"
	worker.Type = "service_worker"
	pre.Subtype = "prerender"
	s.list(append(input, foreign, worker, pre))
	if len(s.state.Tabs) != 2 || s.state.Total != 8 || len(s.state.Skipped) != 6 {
		t.Fatal("incorrect scope or diagnostics")
	}
	a, b := s.state.Tabs[0], s.state.Tabs[1]
	if a.Origin != "https://orders.test" || a.Title != "客户 订单" || a.Number == b.Number || a.Key == b.Key {
		t.Fatal("lost distinct page identities")
	}
	data, _ := json.Marshal(s.state)
	for _, secret := range []string{"ticket", "private", "token", "raw-target", "hidden", "pass", "sensitive"} {
		if strings.Contains(string(data), secret) {
			t.Fatal("state exposed private target data")
		}
	}
	diagnostic, _ := json.Marshal(s.state.Skipped)
	if strings.Contains(string(diagnostic), "客户") || strings.Contains(string(diagnostic), "orders") {
		t.Fatal("unsafe diagnostic")
	}
	second.Title = second.URL
	s.list([]target{second, first})
	if s.state.Tabs[0].Key != a.Key || s.state.Tabs[1].Key != b.Key || s.state.Tabs[1].Title != "未命名页面" {
		t.Fatal("reordered or reflected URL title")
	}
	first.URL += "2"
	s.list([]target{first, second})
	if _, err := s.selected(a.Key); err != errChanged {
		t.Fatal("old fragment accepted")
	}
	s.list([]target{first})
	s.list([]target{first, second})
	if _, err := s.selected(b.Key); err != errChanged {
		t.Fatal("closed target accepted")
	}
}

func TestOrigin(t *testing.T) {
	for raw, want := range map[string]string{
		"http://localhost:80/": "http://localhost",
		"https://[::1]:8443/a": "https://[::1]:8443",
		"https://[::1]:443/a":  "https://[::1]",
		"https://:8080/":       "", "https://a:0/": "", "https://a:/": "", "not-a-page": "",
		"https://@server.test": "", "blob:https://example.test/object": "", "data:,sample": "",
	} {
		if got, _ := origin(raw); got != want {
			t.Errorf("%q got %q, want %q", raw, got, want)
		}
	}
}

func TestActivePort(t *testing.T) {
	file := filepath.Join(t.TempDir(), "DevToolsActivePort")
	for _, tc := range []struct {
		content string
		port    int
	}{
		{"7333\r\n/devtools/browser/test-id\r\n", 7333},
		{"90000\n/devtools/browser/id", 0}, {"7333\n/devtools/page/id", 0}, {"7333\n/devtools/browser/id?x", 0},
		{"7333\nws://localhost:7333/devtools/browser/id", 0},
	} {
		if err := os.WriteFile(file, []byte(tc.content), 0600); err != nil {
			t.Fatal(err)
		}
		if port, _ := activePort(file); port != tc.port {
			t.Fatalf("got port %d, want %d", port, tc.port)
		}
	}
}

func TestRejectUnsafeEndpoints(t *testing.T) {
	for _, kind := range []string{"redirect", "upgrade redirect", "remote", "other port", "wrong browser", "userinfo", "query", "stale file", "unconfirmed", "invalid port"} {
		t.Run(kind, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if kind == "redirect" || r.URL.Path != "/json/version" {
					if r.URL.Path == "/forbidden" {
						t.Error("redirect followed")
						return
					}
					http.Redirect(w, r, "/forbidden", http.StatusFound)
					return
				}
				socket := "ws://" + r.Host + "/devtools/browser/fake"
				product := "Edg/135"
				switch kind {
				case "remote":
					socket = "ws://example.invalid/devtools/browser/fake"
				case "other port":
					socket = "ws://127.0.0.1:1/devtools/browser/fake"
				case "wrong browser":
					product = "Chrome/135"
				case "userinfo":
					socket = "ws://private@" + r.Host + "/devtools/browser/fake"
				case "query":
					socket += "?token=private"
				}
				_ = json.NewEncoder(w).Encode(map[string]string{"Browser": product, "webSocketDebuggerUrl": socket})
			}))
			defer server.Close()
			port := server.Listener.Addr().(*net.TCPAddr).Port
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			var err error
			want := int32(1)
			switch kind {
			case "unconfirmed":
				m := New()
				defer m.Shutdown()
				_, err = m.Do(ctx, "connect", Request{Port: port})
				want = 0
			case "invalid port":
				_, err = connect(ctx, 65536, "")
				want = 0
			case "stale file":
				_, err = connect(ctx, port, "/devtools/browser/previous")
			default:
				_, err = connect(ctx, port, "")
			}
			if kind == "upgrade redirect" {
				want = 2
			}
			if err == nil || strings.Contains(err.Error(), "private") || requests.Load() != want {
				t.Fatalf("err=%v count=%d want %d", err, requests.Load(), want)
			}
		})
	}
}

type fakeBrowser struct {
	probe        *fakeProbe
	diagnosis    func(string) any
	display      func(string) Display
	pageVersion  atomic.Int32
	failSecond   atomic.Bool
	closed       atomic.Bool
	disconnected atomic.Bool
	detached     atomic.Int32
}

func (f *fakeBrowser) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/json/version" {
		_ = json.NewEncoder(w).Encode(map[string]string{"Browser": "Edg/135", "webSocketDebuggerUrl": "ws://" + r.Host + "/devtools/browser/test"})
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx := context.Background()
	for {
		var call struct {
			ID                int
			Method, SessionID string
			Params            struct {
				TargetID, SessionID, FrameID string
				ContextID                    int
				Expression                   string
			}
		}
		if wsjson.Read(ctx, c, &call) != nil || f.disconnected.Load() {
			return
		}
		msg := map[string]any{"id": call.ID, "sessionId": call.SessionID}
		result := map[string]any{}
		const address = "https://same.test/orders?private=value"
		switch call.Method {
		case "Browser.getVersion":
			result["product"] = "Edg/135"
		case "Target.getBrowserContexts":
			result["defaultBrowserContextId"] = "only"
		case "Target.getTargets":
			result["targetInfos"] = []target{
				{TargetID: "A", BrowserContextID: "only", Type: "page", URL: address, Title: "test"},
				{TargetID: "B", BrowserContextID: "only", Type: "page", URL: address, Title: "test"},
			}
		case "Target.attachToTarget":
			result["sessionId"] = "session-" + call.Params.TargetID
			if f.failSecond.Load() && call.Params.TargetID == "B" {
				msg["error"] = map[string]any{"message": address}
			}
		case "Page.enable":
		case "Target.setDiscoverTargets":
		case "Target.activateTarget":
		case "Page.getFrameTree":
			if f.probe != nil {
				result["frameTree"] = f.probe.tree(call.SessionID, address)
			} else {
				result["frameTree"] = map[string]any{"frame": map[string]any{"id": "main", "url": address, "loaderId": fmt.Sprint(f.pageVersion.Load())}}
			}
		case "Page.createIsolatedWorld":
			if call.Params.FrameID == "child" {
				f.probe.childWorlds.Add(1)
				result["executionContextId"] = 2
			} else {
				result["executionContextId"] = 1
			}
		case "DOM.getFrameOwner":
			result["backendNodeId"] = 3
		case "DOM.resolveNode":
			result["object"] = map[string]string{"objectId": "owner"}
		case "Runtime.callFunctionOn":
			result["result"] = map[string]any{"value": host{HasSrc: true}}
		case "Runtime.releaseObject":
		case "Runtime.evaluate":
			if call.Params.Expression == displayJS && f.display != nil {
				result["result"] = map[string]any{"value": f.display(call.SessionID)}
			} else if f.diagnosis != nil {
				result["result"] = map[string]any{"value": f.diagnosis(call.SessionID)}
			} else {
				result["result"] = map[string]any{"value": f.probe.evaluate(call.SessionID, call.Params.ContextID)}
			}
		case "Target.detachFromTarget":
			f.detached.Add(1)
		case "Browser.close":
			f.closed.Store(true)
		default:
			msg["error"] = map[string]string{"message": address}
		}
		msg["result"] = result
		if wsjson.Write(ctx, c, msg) != nil {
			return
		}
	}
}

func TestBindingLifecycle(t *testing.T) {
	f := &fakeBrowser{}
	server := httptest.NewServer(http.HandlerFunc(f.serve))
	defer server.Close()
	port := server.Listener.Addr().(*net.TCPAddr).Port
	m := New()
	defer m.Shutdown()
	do := func(action string, req Request) State {
		t.Helper()
		state, err := m.Do(t.Context(), action, req)
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	tabs := do("connect", Request{Port: port, Confirmed: true}).Tabs
	a, b := tabs[0].Key, tabs[1].Key
	for _, pair := range []Pair{{a, a}, {"", b}, {"stale", b}} {
		if state, err := m.Do(t.Context(), "bind", Request{Pair: pair}); err == nil || state.Bound != nil {
			t.Fatal("accepted invalid pair")
		}
	}
	req := Request{Pair: Pair{a, b}}
	f.failSecond.Store(true)
	state, err := m.Do(t.Context(), "bind", req)
	if err == nil || strings.Contains(err.Error(), "private") || state.Bound != nil || f.detached.Load() != 1 {
		t.Fatal("failed to roll back half binding")
	}
	f.failSecond.Store(false)
	state = do("bind", req)
	if state.Bound == nil || *state.Bound != req.Pair {
		t.Fatal("binding not stored")
	}
	if do("status", Request{}).Bound == nil {
		t.Fatal("dropped valid binding")
	}
	f.pageVersion.Add(1)
	if next := do("status", Request{}); next.Bound != nil || next.Notice == "" {
		t.Fatal("same-URL reload not detected")
	}
	do("bind", req)
	if do("unbind", Request{}).Bound != nil {
		t.Fatal("failed to unbind")
	}
	do("disconnect", Request{})
	if f.closed.Load() {
		t.Fatal("closed external Edge")
	}
	reconnected := do("connect", Request{Port: port, Confirmed: true})
	if slices.Equal(reconnected.Tabs, tabs) {
		t.Fatal("connection reused keys")
	}
	f.disconnected.Store(true)
	if state, err := m.Do(t.Context(), "refresh", Request{}); err != errLost || state.Connected || len(state.Tabs) != 0 {
		t.Fatal("kept stale connection")
	}
	f.disconnected.Store(false)
	client, err := connect(t.Context(), port, "/devtools/browser/test")
	if err != nil {
		t.Fatal(err)
	}
	m.active, err = start(t.Context(), client, true)
	if err != nil {
		t.Fatal(err)
	}
	m.Shutdown()
	if !f.closed.Load() {
		t.Fatal("owned browser not closed on shutdown")
	}
}

func TestObserveOnlyBoundMainFrame(t *testing.T) {
	s := &session{bound: []document{{sessionID: "bound", frameID: "top"}}}
	s.observe("other", "Page.frameNavigated", json.RawMessage(`{"frame":{"id":"other"}}`))
	s.observe("bound", "Page.frameNavigated", json.RawMessage(`{"frame":{"id":"child","parentId":"top"}}`))
	s.observe("bound", "Page.navigatedWithinDocument", json.RawMessage(`{"frameId":"child"}`))
	if s.dirty {
		t.Fatal("unrelated frame invalidated pair")
	}
	s.observe("bound", "Page.navigatedWithinDocument", json.RawMessage(`{"frameId":"top"}`))
	if !s.dirty {
		t.Fatal("missed change to main document")
	}
}

func TestCancelConnecting(t *testing.T) {
	waiting := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(waiting)
		<-r.Context().Done()
	}))
	defer server.Close()
	m := New()
	defer m.Shutdown()
	result := make(chan error, 1)
	go func() {
		_, err := m.Do(t.Context(), "connect", Request{Confirmed: true, Port: server.Listener.Addr().(*net.TCPAddr).Port})
		result <- err
	}()
	select {
	case <-waiting:
	case <-time.After(2 * time.Second):
		t.Fatal("no discovery request")
	}
	m.Cancel()
	select {
	case err := <-result:
		if err == nil || err.Error() != "已取消连接" {
			t.Fatalf("unexpected result %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancel blocked on connect lock")
	}
	if state, err := m.Do(t.Context(), "status", Request{}); err != nil || state.Connected {
		t.Fatal("cancelled manager unusable")
	}
}
