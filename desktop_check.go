package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"ui-compare/internal/comparison"
	"ui-compare/internal/edge"
)

//go:embed desktop_check.js
var desktopCheckJS string

// Only self-test windows serve synthetic tabs. No actions can reach the
// user's Edge session, preferences, file dialogs or evidence directories.
func checkAssets(assets http.Handler, done chan<- bool) http.Handler {
	const (
		reversed = 1
		bound    = 2
	)
	var stage atomic.Int32
	mux := http.NewServeMux()
	mux.Handle("GET /", assets)
	mux.Handle("GET /api/", http.NotFoundHandler())
	mux.Handle("GET /api/scenarios", assets)
	mux.Handle("GET /api/capture", assets)
	finish := func(w http.ResponseWriter, passed bool) {
		w.WriteHeader(http.StatusNoContent)
		select {
		case done <- passed:
		default:
		}
	}
	mux.HandleFunc("POST /api/self-test/fail", func(w http.ResponseWriter, r *http.Request) { finish(w, false) })
	mux.HandleFunc("POST /api/self-test/pass", func(w http.ResponseWriter, r *http.Request) { finish(w, stage.Load() == bound) })
	tabs := func(w http.ResponseWriter, r *http.Request) {
		state := edge.State{Connected: true, Managed: true, Total: 3, Skipped: map[string]int{}}
		for i, key := range []string{"a", "b", "c"} {
			state.Tabs = append(state.Tabs, edge.Tab{Key: key, Number: i + 1, Title: "订单", Origin: "https://orders.test"})
		}
		if stage.Load() >= reversed {
			slices.Reverse(state.Tabs)
		}
		if stage.Load() == bound {
			state.Bound = &edge.Pair{Before: "c", After: "b"}
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(state)
	}
	mux.HandleFunc("GET /api/edge", tabs)
	mux.HandleFunc("POST /api/edge/refresh", func(w http.ResponseWriter, r *http.Request) {
		stage.CompareAndSwap(0, reversed)
		tabs(w, r)
	})
	mux.HandleFunc("POST /api/edge/bind", func(w http.ResponseWriter, r *http.Request) {
		var pair edge.Pair
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&pair) != nil || pair.Before != "c" || pair.After != "b" || !stage.CompareAndSwap(reversed, bound) {
			finish(w, false)
			return
		}
		tabs(w, r)
	})
	return mux
}

func checkReport(ctx context.Context) bool {
	dir, err := os.MkdirTemp("", "UICompare-check-*")
	if err != nil {
		return false
	}
	defer os.RemoveAll(dir)
	r, err := comparison.Run(ctx, comparison.Options{Mode: "demo", Output: dir, Threshold: 12}, nil)
	if err != nil || r.Status != "complete" || r.Verdict != "changed" || len(r.Regions) != 1 || r.Regions[0].Changed == nil || *r.Regions[0].Changed != 800 {
		return false
	}
	report, err := os.ReadFile(filepath.Join(r.Dir, "report.html"))
	return err == nil && bytes.Contains(report, []byte("800 个变化像素"))
}

func desktopSelfTest(ctx context.Context, out io.Writer) int {
	if !checkReport(ctx) {
		if ctx.Err() == context.Canceled {
			return 130
		}
		fmt.Fprintln(out, "桌面自检失败，未能生成预期的合成差异报告")
		return 3
	}
	// Never execute the UI check against an external development server.
	if os.Unsetenv("FRONTEND_DEVSERVER_URL") != nil {
		return 1
	}
	tasks := newDesktop()
	opts, window := tasks.options()
	done := make(chan bool, 1)
	opts.Assets.Handler = checkAssets(opts.Assets.Handler, done)
	window.JS = desktopCheckJS
	opts.DisableDefaultSignalHandler = true
	opts.ErrorHandler = func(error) { fmt.Fprintln(out, "桌面自检运行时异常") }
	var code atomic.Int32
	code.Store(2)
	opts.OnShutdown = func() {
		tasks.shutdown()
		// AppKit can terminate without returning from Run. Closing the
		// window before the binding was verified must not look successful.
		if n := code.Load(); n != 0 {
			fmt.Fprintln(out, "桌面自检未完成，请检查 WebView 和标签选择")
			os.Exit(int(n))
		}
	}
	app := application.New(opts)
	app.Window.NewWithOptions(window)
	go func() {
		select {
		case passed := <-done:
			if passed {
				code.Store(0)
				fmt.Fprintln(out, "桌面自检通过，已验证配置文件加载、标签刷新与交换、合成差异报告")
			}
		case <-ctx.Done():
			code.Store(130)
		case <-time.After(30 * time.Second):
		}
		app.Quit()
	}()
	if app.Run() != nil {
		fmt.Fprintln(out, "桌面自检启动失败")
		return 1
	}
	return int(code.Load())
}
