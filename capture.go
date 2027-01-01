package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"ui-compare/internal/capture"
	"ui-compare/internal/comparison"
	"ui-compare/internal/edge"
)

// Use a separate worker lock so cancellation and progress never queue behind
// the Edge command stream. Native dialogs are the only source of output paths.
type liveTasks struct {
	*offline
	manager *edge.Manager
	opts    edge.CaptureOptions
	preview *edge.Preview
	seen    map[string]bool
}

func newLiveTasks(m *edge.Manager) *liveTasks {
	c := &liveTasks{offline: newOffline(), manager: m}
	c.state.Mode = "auto"
	return c
}

type liveState struct {
	Scope     string              `json:"scope"`
	Output    string              `json:"output,omitempty"`
	Threshold int                 `json:"threshold"`
	Running   bool                `json:"running"`
	Progress  comparison.Progress `json:"progress"`
	Result    *summary            `json:"result,omitempty"`
	Error     string              `json:"error,omitempty"`
	Preview   *edge.Preview       `json:"preview,omitempty"`
}

type startCapture struct {
	edge.Access
	Scope     string `json:"scope"`
	Threshold *int   `json:"threshold"`
	capture.MaskOptions
}
type previewAction struct {
	Revision uint64 `json:"revision"`
	Side     string `json:"side,omitempty"`
}

func (c *liveTasks) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/capture", c.serve)
	mux.HandleFunc("GET /api/capture/preview/{side}", c.image)
	mux.HandleFunc("POST /api/capture/{action}", c.serve)
}

func (c *liveTasks) image(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	side := r.PathValue("side")
	revision, err := strconv.ParseUint(r.URL.Query().Get("revision"), 10, 64)
	c.mu.Lock()
	v := c.preview
	if err != nil || c.closing || c.state.Running || v == nil || v.Revision != revision || len(v.Image(side)) == 0 {
		c.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	c.mu.Unlock()
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if n, err := w.Write(v.Image(side)); err == nil && n == len(v.Image(side)) && r.Method == http.MethodGet {
		c.mu.Lock()
		if c.preview == v && !c.state.Running {
			c.seen[side] = true
		}
		c.mu.Unlock()
	}
}

func (c *liveTasks) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	action := r.PathValue("action")
	var start *startCapture
	var choice *previewAction
	var empty *struct{}
	if action != "" {
		var payload any
		switch action {
		case "run":
			payload = &start
		case "confirm", "discard", "repick":
			payload = &choice
		case "output", "open", "cancel":
			payload = &empty
		default:
			http.NotFound(w, r)
			return
		}
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
		dec.DisallowUnknownFields()
		if media != "application/json" || dec.Decode(payload) != nil || dec.Decode(new(any)) != io.EOF || start == nil && choice == nil && empty == nil {
			http.Error(w, "无效的采集请求", http.StatusBadRequest)
			return
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closing || c.picking || c.state.Running && action != "" && action != "cancel" {
		http.Error(w, "采集任务正忙", http.StatusConflict)
		return
	}
	if choice != nil && (c.preview == nil || choice.Revision != c.preview.Revision) || c.preview != nil && (action == "run" || action == "output") {
		http.Error(w, "请刷新并核对当前选区", http.StatusConflict)
		return
	}
	switch action {
	case "output":
		c.picking = true
		c.mu.Unlock()
		path, err := c.pick("output")
		c.mu.Lock()
		c.picking = false
		if err != nil || c.closing {
			http.Error(w, "无法打开目录选择窗口", http.StatusConflict)
			return
		}
		if path != "" {
			c.state.Paths["output"] = path
			c.state.Result = nil
			c.state.Error = ""
		}
	case "run":
		if err := c.run(start); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	case "repick":
		if choice.Side != "before" && choice.Side != "after" {
			http.Error(w, "请选择重选的一侧", http.StatusBadRequest)
			return
		}
		c.work(c.opts, choice.Side)
	case "confirm":
		if !c.seen["before"] || !c.seen["after"] {
			http.Error(w, "请先核对两侧脱敏预览", http.StatusConflict)
			return
		}
		opts := c.opts
		opts.Preview = c.preview
		c.work(opts, "")
	case "discard":
		c.manager.Discard(c.preview)
		c.preview, c.seen, c.opts = nil, nil, edge.CaptureOptions{}
		c.state.Error = ""
	case "cancel":
		if c.cancel != nil {
			c.cancel()
		}
	case "open":
		if c.state.Result == nil || c.state.Error != "" {
			http.Error(w, "没有可打开的采集报告", http.StatusBadRequest)
			return
		}
		path := c.state.Result.Report
		c.mu.Unlock()
		err := c.open(path)
		c.mu.Lock()
		if err != nil {
			http.Error(w, "请从保存目录手动打开报告", http.StatusConflict)
			return
		}
	}
	s := c.state
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(liveState{Scope: s.Mode, Output: s.Paths["output"], Threshold: s.Threshold, Running: s.Running,
		Progress: s.Progress, Error: s.Error, Result: s.Result, Preview: c.preview})
}

func (c *liveTasks) run(req *startCapture) error {
	if req.Before == "" || req.After == "" || req.Before == req.After || req.Review == "" || !req.Confirmed {
		return errors.New("请先核对绑定、探测和采集权限")
	}
	switch req.Scope {
	case "auto", "page", "dialog", "manual":
	default:
		return errors.New("采集范围无效")
	}
	output := c.state.Paths["output"]
	if output == "" || req.Threshold == nil || *req.Threshold < 0 || *req.Threshold > 255 {
		return errors.New("请检查保存目录和差异阈值")
	}
	if req.IgnoreTime == "" || req.ValueMasks.Rules == nil {
		return errors.New("请检查遮挡设置")
	}
	masks, err := req.MaskOptions.Normalize()
	if err != nil {
		return err
	}
	c.work(edge.CaptureOptions{Access: req.Access, MaskOptions: masks, Threshold: *req.Threshold, Scope: req.Scope, Output: output}, "")
	return nil
}

func (c *liveTasks) work(opts edge.CaptureOptions, side string) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	c.cancel, c.done = cancel, done
	old := c.preview
	c.preview, c.seen, c.opts = nil, nil, edge.CaptureOptions{}
	c.state = taskState{Paths: c.state.Paths, Running: true, Mode: opts.Scope, Threshold: opts.Threshold}
	notify := func(p comparison.Progress) { c.mu.Lock(); c.state.Progress = p; c.mu.Unlock() }
	go func() {
		defer close(done)
		defer cancel()
		var err error
		var preview *edge.Preview
		var result *comparison.Result
		if opts.Scope == "manual" && opts.Preview == nil {
			preview, err = c.manager.Preview(ctx, opts, old, side, notify)
			if err != nil {
				preview = old
			}
		} else {
			result, err = c.manager.Capture(ctx, opts, notify)
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		c.cancel = nil
		c.state.Running = false
		if preview != nil {
			c.preview, c.opts, c.seen = preview, opts, map[string]bool{}
		}
		if err != nil {
			c.state.Error = err.Error()
			if errors.Is(err, context.Canceled) {
				c.state.Error = "已取消点选"
			}
			return
		}
		if result != nil {
			c.state.Result = summarize(result)
		}
	}()
}
