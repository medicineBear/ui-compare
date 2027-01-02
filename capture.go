package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"

	"ui-compare/internal/capture"
	"ui-compare/internal/comparison"
	"ui-compare/internal/edge"
)

// Use a separate worker lock so cancellation and progress never queue behind
// the Edge command stream. The WebView supplies only a single directory name.
type liveTasks struct {
	*offline
	manager   *edge.Manager
	opts      edge.CaptureOptions
	preview   *edge.Preview
	seen      map[string]bool
	importRev uint64
	importCfg *capture.Config
	imported  *importSummary
	// captureFn is an internal test seam; production always uses the manager.
	captureFn func(context.Context, edge.CaptureOptions, func(comparison.Progress)) (*comparison.Result, error)
}

func newLiveTasks(m *edge.Manager, folders *reportFolders) *liveTasks {
	c := &liveTasks{offline: newReportTask(folders), manager: m}
	c.state.Mode = "auto"
	return c
}

type liveState struct {
	outputState
	Destination string              `json:"destination,omitempty"`
	Scope       string              `json:"scope"`
	Output      string              `json:"output,omitempty"`
	Threshold   int                 `json:"threshold"`
	Running     bool                `json:"running"`
	Progress    comparison.Progress `json:"progress"`
	Result      *summary            `json:"result,omitempty"`
	Error       string              `json:"error,omitempty"`
	Preview     *edge.Preview       `json:"preview,omitempty"`
	Import      *importSummary      `json:"import,omitempty"`
}

// importSummary never contains private configuration fields. The validated
// Config stays in memory until capture confirms and consumes it.
type importSummary struct {
	Revision uint64 `json:"revision"`
	capture.ConfigSummary
}

type startCapture struct {
	edge.Access
	RunName        string `json:"runName"`
	AutoOpen       bool   `json:"autoOpen"`
	Scope          string `json:"scope"`
	Threshold      *int   `json:"threshold"`
	ImportRevision uint64 `json:"importRevision,omitempty"`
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
		case "import", "clearimport":
			payload = &empty
		case "output", "default", "folder", "open", "cancel":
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
	if choice != nil && (c.preview == nil || choice.Revision != c.preview.Revision) || c.preview != nil && (action == "run" || action == "output" || action == "default" || action == "import") {
		http.Error(w, "请刷新并核对当前选区", http.StatusConflict)
		return
	}
	switch action {
	case "":
		if !c.state.Running && c.preview == nil {
			c.refreshOutput()
		}
	case "output", "default", "folder", "open":
		if !c.reportAction(w, action) {
			return
		}
	case "import":
		if !c.importScene(w) {
			return
		}
	case "clearimport":
		c.importCfg, c.imported = nil, nil
		c.importRev++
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
		if err := opts.Folder.Check(opts.Output); err != nil {
			http.Error(w, err.Error()+"。请放弃预览并重新确认保存位置", http.StatusConflict)
			return
		}
		opts.Preview = c.preview
		c.work(opts, "")
	case "discard":
		c.manager.Discard(c.preview)
		c.preview, c.seen, c.opts = nil, nil, edge.CaptureOptions{}
		c.state.Error = ""
		c.refreshOutput()
	case "cancel":
		if c.cancel != nil {
			c.cancel()
		}
	}
	s := c.state
	var destination string
	if c.preview != nil {
		destination = filepath.Join(c.opts.Output, c.opts.Folder.Name)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(liveState{Scope: s.Mode, Output: s.Paths["output"], Threshold: s.Threshold, Running: s.Running,
		Progress: s.Progress, Error: s.Error, Result: s.Result, Preview: c.preview, Import: c.imported,
		outputState: s.outputState, Destination: destination})
}

func (c *liveTasks) importScene(w http.ResponseWriter) bool {
	c.picking = true
	c.mu.Unlock()
	path, err := c.pick("scene")
	c.mu.Lock()
	c.picking = false
	if err != nil || c.closing {
		http.Error(w, "无法打开配置文件选择窗口", http.StatusConflict)
		return false
	}
	if path == "" {
		return true
	}
	cfg, err := capture.ReadConfig(path)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return false
	}
	summary, err := cfg.Summary()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return false
	}
	c.importRev++
	c.importCfg = cfg
	c.imported = &importSummary{Revision: c.importRev, ConfigSummary: summary}
	return true
}

func (c *liveTasks) run(req *startCapture) error {
	if req.Before == "" || req.After == "" || req.Before == req.After || req.Review == "" || !req.Confirmed {
		return errors.New("请先完成绑定和页面探测，并核对采集权限")
	}
	imported, err := c.importedConfig(req)
	if err != nil {
		return err
	}
	output := c.state.Paths["output"]
	if output == "" || req.Threshold == nil || *req.Threshold < 0 || *req.Threshold > 255 {
		return errors.New("请检查保存目录和差异阈值")
	}
	var masks capture.MaskOptions
	if imported == nil {
		switch req.Scope {
		case "auto", "page", "dialog", "manual":
		default:
			return errors.New("采集范围无效")
		}
		if req.IgnoreTime == "" || req.ValueMasks.Rules == nil {
			return errors.New("请检查遮挡设置")
		}
		if masks, err = req.MaskOptions.Normalize(); err != nil {
			return err
		}
	}
	folder, err := c.runFolder(req.RunName)
	if err != nil {
		return err
	}
	c.autoOpen = req.AutoOpen
	if imported != nil {
		// The validated file config owns scope, masks, state, regions and
		// dialog selectors. Consume it atomically before the worker starts so
		// a cancelled or finished capture cannot reuse stale input.
		c.importCfg, c.imported = nil, nil
		c.importRev++
		c.work(edge.CaptureOptions{Access: req.Access, Scope: imported.Scope, Threshold: *req.Threshold,
			Output: output, Folder: folder, Config: imported}, "")
		return nil
	}
	// Any accepted capture replaces the staged import, including a built-in
	// capture after a discarded or superseded UI selection.
	c.importCfg, c.imported = nil, nil
	c.importRev++
	c.work(edge.CaptureOptions{Access: req.Access, MaskOptions: masks, Threshold: *req.Threshold, Scope: req.Scope, Output: output, Folder: folder}, "")
	return nil
}

func (c *liveTasks) importedConfig(req *startCapture) (*capture.Config, error) {
	if req.ImportRevision == 0 {
		return nil, nil
	}
	if c.importCfg == nil || req.ImportRevision != c.importRev {
		return nil, errors.New("导入的配置文件已变更或已取消，请重新导入")
	}
	return c.importCfg, nil
}

func (c *liveTasks) work(opts edge.CaptureOptions, side string) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	c.cancel, c.done = cancel, done
	old := c.preview
	c.preview, c.seen, c.opts = nil, nil, edge.CaptureOptions{}
	c.state = taskState{Paths: c.state.Paths, Running: true, Mode: opts.Scope, Threshold: opts.Threshold,
		outputState: outputState{OutputWarning: c.state.OutputWarning}}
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
		} else if c.captureFn != nil {
			result, err = c.captureFn(ctx, opts, notify)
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
				if opts.Scope == "manual" {
					c.state.Error = "已取消点选"
				} else {
					c.state.Error = "已取消采集"
				}
			}
			return
		}
		if result != nil {
			c.finishReport(result)
		}
	}()
}
