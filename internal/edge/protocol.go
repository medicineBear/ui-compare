// Package edge manages a dedicated, local Edge instance. No CDP addresses,
// target IDs, session IDs or full business URLs cross the desktop API.
package edge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

var (
	errConnect  = errors.New("无法连接本机专用 Edge，请检查调试端口、浏览器版本和企业策略")
	errLost     = errors.New("Edge 连接已断开，请重新连接并选择标签页")
	errCommand  = errors.New("Edge 无法完成此操作，请检查专用窗口并刷新标签页")
	errChanged  = errors.New("所选标签已关闭、跳转或刷新，请重新选择并绑定")
	browserPath = regexp.MustCompile(`^/devtools/browser/[a-zA-Z0-9_-]+$`)
)

// Commands are serialized by Manager. While waiting for a response, consume
// navigation notifications in wire order, including those queued between calls.
type protocol struct {
	// The CLI can bind two independent profiles. Session commands must
	// follow the socket that attached the target, including OOPIFs.
	sessions map[string]*protocol
	ws       *websocket.Conn
	exited   <-chan struct{}
	process  *os.Process // only assigned by launchProfile
	port     int
	path     string
	next     int
	onEvent  func(string, string, json.RawMessage)
}

func connect(ctx context.Context, port int, expectedPath string) (*protocol, error) {
	if port < 1 || port > 65535 {
		return nil, errConnect
	}
	addr := "127.0.0.1:" + strconv.Itoa(port)
	// A dedicated transport ignores environment proxies. Redirects are
	// forbidden on both the HTTP discovery and the WebSocket upgrade.
	client := &http.Client{
		Transport:     &http.Transport{MaxResponseHeaderBytes: 64 << 10},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/json/version", nil)
	if err != nil {
		return nil, errConnect
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, errConnect
	}
	defer res.Body.Close()
	var version struct {
		Browser   string
		UserAgent string `json:"User-Agent"`
		Socket    string `json:"webSocketDebuggerUrl"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&version) != nil {
		return nil, errConnect
	}
	if !isEdge(version.Browser, version.UserAgent) {
		return nil, errConnect
	}
	path, ok := strings.CutPrefix(version.Socket, "ws://"+addr)
	if !ok || !browserPath.MatchString(path) || (expectedPath != "" && expectedPath != path) {
		return nil, errConnect
	}
	conn, _, err := websocket.Dial(ctx, "ws://"+addr+path, &websocket.DialOptions{HTTPClient: client})
	if err != nil {
		return nil, errConnect
	}
	conn.SetReadLimit(8 << 20)
	p := &protocol{ws: conn}
	var info struct{ Product, UserAgent string }
	if p.call(ctx, "", "Browser.getVersion", nil, &info) != nil || !isEdge(info.Product, info.UserAgent) {
		p.close()
		return nil, errConnect
	}
	return p, nil
}

func isEdge(product, agent string) bool {
	return strings.HasPrefix(product, "Edg/") || strings.HasPrefix(product, "Microsoft Edge/") ||
		strings.Contains(agent, " Edg/")
}

func (p *protocol) close() { _ = p.ws.CloseNow() }

func (p *protocol) call(ctx context.Context, session, method string, params any, out any) error {
	if session != "" && p.sessions != nil {
		p = p.sessions[session]
		if p == nil {
			return errChanged
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// A cancelled WebSocket read destroys the connection. Finish this
	// bounded command on managed Edge so Shutdown can still close it.
	deadline := time.Now().Add(10 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if p.process != nil {
		ctx = context.WithoutCancel(ctx)
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	p.next++
	request := struct {
		ID      int    `json:"id"`
		Session string `json:"sessionId,omitempty"`
		Method  string `json:"method"`
		Params  any    `json:"params,omitempty"`
	}{p.next, session, method, params}
	if wsjson.Write(ctx, p.ws, request) != nil {
		return errLost
	}
	for {
		var msg struct {
			ID                    int
			SessionID, Method     string
			Result, Params, Error json.RawMessage
		}
		if wsjson.Read(ctx, p.ws, &msg) != nil {
			return errLost
		}
		if msg.Method != "" {
			if p.onEvent != nil {
				p.onEvent(msg.SessionID, msg.Method, msg.Params)
			}
			continue
		}
		// When a child renderer has already detached, the browser itself
		// rejects the pending command without a sessionId. Never accept a
		// result on another session, but keep the parent socket usable.
		if msg.ID == p.next && msg.SessionID == "" && msg.Error != nil && msg.Result == nil {
			return errCommand
		}
		if msg.ID != p.next || msg.SessionID != session {
			return errLost
		}
		if msg.Error != nil || msg.Result == nil {
			return errCommand
		}
		if out != nil && json.Unmarshal(msg.Result, out) != nil {
			return errCommand
		}
		return nil
	}
}
