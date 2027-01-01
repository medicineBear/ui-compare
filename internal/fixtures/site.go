// Package fixtures serves only UI Compare's synthetic, offline test content.
// The Edge connection and capture packages do not need a network service
// for any non-demo operation.
package fixtures

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Site owns a loopback server for one demo run. Both sides use independent
// login markers; localhost is deliberately a different site from 127.0.0.1.
type Site struct {
	Before, After string
	Allow         []string

	server *http.Server
	routes map[string]string
	config Options
	mu     sync.Mutex
	closed bool
	steps  map[string][]string
}

// Options is a copy of the immutable destinations chosen when the listener
// started. Browser commands must never navigate to caller-supplied addresses.
type Options struct {
	Before, After, Embedded string
	Complex, Login, Dialog  bool
}

func (s *Site) Options() (Options, bool) {
	if s == nil {
		return Options{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.config
	if s.server == nil || s.closed || s.Before != c.Before || s.After != c.After || len(s.Allow) != 1 || s.Allow[0] != c.Embedded {
		return Options{}, false
	}
	return c, true
}

// Owns distinguishes actual fixture routes from arbitrary pages on loopback.
func (s *Site) Owns(url string) bool {
	_, valid := s.Options()
	return valid && s.routes[url] != ""
}

var sides = [...]string{"before", "after"}

func New(complex, login, dialog bool) (*Site, error) {
	if !complex && (login || dialog) {
		return nil, errors.New("登录和弹窗演示需要使用复杂订单页面")
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, errors.New("无法启动本机演示页面")
	}
	mainHost := l.Addr().String()
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	embeddedHost := "localhost:" + port
	main := "http://" + mainHost
	embedded := "http://" + embeddedHost
	site := &Site{
		Before: main + "/before/", After: main + "/after/",
		Allow: []string{embedded}, steps: map[string][]string{"before": {}, "after": {}},
	}
	pages := map[string]string{}
	site.routes = pages
	site.config = Options{site.Before, site.After, embedded, complex, login, dialog}
	for _, side := range sides {
		if complex {
			orders(pages, side, main, embedded, dialog)
		} else {
			simple(pages, side, main, embedded)
		}
	}
	policy := "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; frame-src " + main + " " + embedded + "; frame-ancestors " + main + " " + embedded + "; base-uri 'none'; form-action 'none'"
	serve := func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Security-Policy", policy)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if (req.Host != mainHost && req.Host != embeddedHost) || req.Method != "GET" || req.RequestURI != req.URL.Path {
			http.NotFound(w, req)
			return
		}
		url := "http://" + req.Host + req.URL.Path
		content := pages[url]
		if login {
			content = site.loggedContent(req, url, content, "ui-compare-demo-"+port)
		}
		if content == "" {
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, content)
	}
	site.server = &http.Server{Handler: http.HandlerFunc(serve), ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 32 << 10}
	go func() { _ = site.server.Serve(l) }()
	return site, nil
}

func (s *Site) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	_ = s.server.Close()
}

// Steps returns only the synthetic login stages. Do not record URLs, headers
// or any cookie values in test output or logs.
func (s *Site) Steps() map[string][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string][]string{}
	for side, seq := range s.steps {
		out[side] = slices.Clone(seq)
	}
	return out
}

func (s *Site) loggedContent(req *http.Request, url, content, cookie string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, side := range sides {
		root := [2]string{s.config.Before, s.config.After}[i]
		if !strings.HasPrefix(req.URL.Path, "/"+side+"/") {
			continue
		}
		path := s.steps[side]
		if url != root && url != root+"login" && (side != "before" || url != root+"home") {
			// The warehouse iframe has its own origin and never receives the
			// parent login marker. Serve only after that side's order page.
			if len(path) == 0 || path[len(path)-1] != "orders" {
				return ""
			}
			return content
		}
		marker, err := req.Cookie(cookie)
		switch {
		case err != nil || marker.Value != "yes" || url == root+"login":
			s.steps[side] = append(path, "login")
			return loginDocument(side, cookie)
		case url == root+"home":
			s.steps[side] = append(path, "home")
			return document(`<nav><b>澄川商贸</b></nav><main><h1>登录成功，当前位于首页</h1><a href="./">返回订单工作台</a></main>`)
		default:
			s.steps[side] = append(path, "orders")
			return content
		}
	}
	return ""
}

func loginDocument(side, cookie string) string {
	version, landing := "升级前", "home"
	if side == "after" {
		version, landing = "升级后", ""
	}
	return document(fmt.Sprintf(`
		<script>history.replaceState(null,'','/%s/login')</script>
		<nav><b>澄川商贸</b><strong>运营工作台</strong><small>%s · 本地演示</small></nav>
		<main style="width:440px;background:white;margin:120px auto;padding:36px;border-radius:14px">
		<small>订单处理中心　/　%s</small>
		<h1 style="margin:12px 0">登录演示工作台</h1>
		<p>使用虚拟操作员，无需账号或密码。</p>
		<button data-demo-login style="width:100%%;margin-top:24px;background:#007363;color:white;border:0;border-radius:6px;padding:14px;font-size:16px"
		onclick="document.cookie='%s=yes; Path=/%s/; Max-Age=1800; SameSite=Lax';location.replace('/%s/%s')">模拟登录</button>
		</main>`, side, version, version, cookie, side, side, landing))
}

// Export creates a standalone pair without starting a server. Never overwrite
// existing evidence or leave one page behind if creating the other fails.
func Export(dir string, dialog bool) error {
	return writePair(dir, [2]string{"before.html", "after.html"}, [2]string{
		orders(nil, "before", "", "", dialog), orders(nil, "after", "", "", dialog),
	})
}

func writePair(dir string, files, contents [2]string) error {
	bad := fmt.Errorf("无法写入，请使用可写目录并确认 %s 和 %s 均不存在", files[0], files[1])
	if dir == "" || os.MkdirAll(dir, 0700) != nil {
		return bad
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return bad
	}
	defer root.Close()
	for i, name := range files {
		f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			_, err = io.WriteString(f, contents[i])
			if e := f.Close(); err == nil {
				err = e
			}
			if err != nil {
				_ = root.Remove(name)
			}
		}
		if err != nil {
			if i > 0 {
				_ = root.Remove(files[0])
			}
			return bad
		}
	}
	return nil
}
