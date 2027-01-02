package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"ui-compare/internal/capture"
)

type syncOutput struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (o *syncOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.Write(p)
}

func (o *syncOutput) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.String()
}

type fixtureTab struct {
	side, target string
}

type passwordInput struct {
	out     *syncOutput
	tabs    [2]fixtureTab
	answers string

	mu       sync.Mutex
	reader   *strings.Reader
	setupErr error
}

func (in *passwordInput) Err() error {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.setupErr
}

func (in *passwordInput) Read(p []byte) (int, error) {
	in.mu.Lock()
	if in.reader == nil && in.setupErr == nil {
		if !strings.Contains(in.out.String(), "人工登录") {
			in.setupErr = errors.New("missing login prompt before opening tabs")
			in.mu.Unlock()
			return 0, in.setupErr
		}
		for _, tab := range in.tabs {
			if err := addReadyTab(tab.side, tab.target); err != nil {
				in.setupErr = err
				in.mu.Unlock()
				return 0, err
			}
		}
		in.reader = strings.NewReader(in.answers)
	}
	if in.setupErr != nil {
		err := in.setupErr
		in.mu.Unlock()
		return 0, err
	}
	reader := in.reader
	in.mu.Unlock()
	return reader.Read(p)
}

func addReadyTab(side, target string) error {
	data, err := os.ReadFile(filepath.Join(".profiles", side, "DevToolsActivePort"))
	if err != nil {
		return err
	}
	fields := strings.Fields(string(data))
	if len(fields) != 2 {
		return errors.New("invalid DevToolsActivePort")
	}
	port, err := strconv.Atoi(fields[0])
	if err != nil || port < 1 || port > 65535 {
		return errors.New("invalid debugging port")
	}
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true}
	client := &http.Client{Timeout: 5 * time.Second, Transport: transport}
	defer transport.CloseIdleConnections()
	endpoint := "http://127.0.0.1:" + strconv.Itoa(port)
	request, err := http.NewRequest(http.MethodPut, endpoint+"/json/new?"+url.QueryEscape(target), nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected new tab status %d", response.StatusCode)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		response, err := client.Get(endpoint + "/json/list")
		if err == nil {
			var tabs []struct{ URL, Title string }
			decodeErr := json.NewDecoder(io.LimitReader(response.Body, 512<<10)).Decode(&tabs)
			response.Body.Close()
			if decodeErr == nil {
				for _, tab := range tabs {
					if tab.URL == target && tab.Title != "" {
						time.Sleep(350 * time.Millisecond)
						return nil
					}
				}
			}
		} else if response != nil {
			response.Body.Close()
		}
		if time.Now().After(deadline) {
			return errors.New("new tab did not finish loading")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestLocalCLIPasswordRelogin(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if !strings.HasPrefix(r.URL.Path, "/pass") {
			http.NotFound(w, r)
			return
		}
		if strings.Contains(r.URL.RawQuery, "ready") {
			fmt.Fprint(w, `<!doctype html><title>synthetic</title><div style="width:280px;height:145px;overflow:auto"><main style="height:390px">ready</main></div>`)
			return
		}
		fmt.Fprint(w, `<!doctype html><title>synthetic</title><input type="password">`)
	}))
	defer site.Close()
	base := site.URL
	for _, tc := range []struct {
		name, answers string
		code          int
		cancelled     bool
	}{
		{"accept", "\n\ny\ny\nYES\n", 0, false},
		{"cancel", "\n\nq\n", 130, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			localCLI(t)
			scene := fmt.Sprintf(`{"scenario":"relogin","before":"%s/passa","after":"%s/passb"}`, base, base)
			if err := os.WriteFile("scene.json", []byte(scene), 0600); err != nil {
				t.Fatal(err)
			}
			out := &syncOutput{}
			input := &passwordInput{out: out, answers: tc.answers, tabs: [2]fixtureTab{
				{side: "before", target: base + "/passa?ready"},
				{side: "after", target: base + "/passb?ready"},
			}}
			ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
			defer cancel()
			code := runLiveCLI(ctx, []string{"discover", "--config", "scene.json"}, input, out, out)
			if err := input.Err(); err != nil {
				t.Fatal("unable to open ready tabs:", err)
			}
			dir := liveRunDir(t, "output")
			assertNoShots(t, dir)
			if code != tc.code {
				t.Fatalf("code %d: %s", code, out.String())
			}
			if tc.cancelled {
				result := liveResult(t, dir)
				if result.Status != "cancelled" || result.Verdict != "unknown" ||
					strings.Count(out.String(), "可见密码框") != 1 || !strings.Contains(out.String(), "确认绑定") || !strings.Contains(out.String(), "操作者取消") {
					t.Fatalf("unexpected cancellation: %s", out.String())
				}
				return
			}
			// A completed discover writes only the discovery file, config and
			// progress, never a comparison manifest or report.
			for _, name := range []string{"manifest.json", "report.html"} {
				if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
					t.Fatalf("unexpected comparison artifact %s", name)
				}
			}
			cfg, err := capture.ReadConfig(filepath.Join(dir, "scene.auto.local.json"))
			if err != nil || len(cfg.Regions) != 1 || len(cfg.Pending) != 0 ||
				!strings.Contains(out.String(), "匹配 1 对，待确认 0 项") || !strings.Contains(out.String(), "确认绑定") {
				t.Fatalf("old or missing page discovered: %v %s", err, out.String())
			}
		})
	}
}
