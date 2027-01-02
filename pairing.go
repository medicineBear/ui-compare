package main

import (
	"bytes"
	"encoding/json"
	"image/png"
	"io"
	"maps"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"

	"ui-compare/internal/comparison"
)

// Pair edits live in this window. An independent offline task owns the native
// pickers, progress, cancellation and report launcher for recomputation.
type pairing struct {
	*offline
	catalog         *comparison.PairSource
	pairs           map[string]string
	revision        uint64
	viewed          map[string]map[string]bool
	previewSlot     chan struct{}
	autoFillWarning string
}

type pairingState struct {
	taskState
	Catalog         *comparison.PairSource `json:"catalog,omitempty"`
	Pairs           map[string]string      `json:"pairs"`
	Revision        uint64                 `json:"revision"`
	Dirty           bool                   `json:"dirty"`
	AutoFillWarning string                 `json:"autoFillWarning,omitempty"`
}

type pairRequest struct {
	RunName  string `json:"runName"`
	AutoOpen bool   `json:"autoOpen"`
	Revision uint64 `json:"revision"`
	Before   string `json:"before"`
	After    string `json:"after"`
}

func newPairing(folders *reportFolders) *pairing {
	return &pairing{offline: newReportTask(folders), pairs: map[string]string{}, previewSlot: make(chan struct{}, 1)}
}

func (p *pairing) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/pairing", p.serve)
	mux.HandleFunc("GET /api/pairing/preview/{side}/{index}", p.preview)
	mux.HandleFunc("POST /api/pairing/{action}", p.serve)
}

func (p *pairing) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req pairRequest
	action := r.PathValue("action")
	if action != "" {
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		var payload *pairRequest
		if media != "application/json" || dec.Decode(&payload) != nil || payload == nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "无效的配对请求", http.StatusBadRequest)
			return
		}
		req = *payload
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closing || p.picking || (p.state.Running && action != "" && action != "cancel") {
		http.Error(w, "配对任务正忙", http.StatusConflict)
		return
	}
	if action != "" && req.Revision != p.revision {
		http.Error(w, "原任务已切换，请刷新配对列表", http.StatusConflict)
		return
	}
	if p.catalog == nil && action != "" && action != "source" && action != "output" {
		http.Error(w, "请先选择已脱敏的原任务目录", http.StatusBadRequest)
		return
	}
	switch action {
	case "":
		if !p.state.Running {
			p.refreshOutput()
			p.autofill()
		}
	case "output", "default", "folder", "open":
		if !p.reportAction(w, action) {
			return
		}
	case "source":
		p.picking = true
		p.mu.Unlock()
		path, err := p.pick(action)
		p.mu.Lock()
		p.picking = false
		if err != nil || p.closing {
			http.Error(w, "无法打开目录选择窗口", http.StatusConflict)
			return
		}
		if path == "" {
			break
		}
		catalog, err := comparison.OpenPairSource(path)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		p.catalog = catalog
		p.revision++
		p.pairs = maps.Clone(catalog.Original)
		p.viewed = map[string]map[string]bool{"before": {}, "after": {}}
		p.state.Paths[action] = path
		p.state.Result, p.state.Error, p.state.OpenWarning = nil, "", ""
		p.autoFillWarning = ""
	case "add", "remove", "reset":
		next := maps.Clone(p.pairs)
		switch action {
		case "add":
			if !p.viewed["before"][req.Before] || !p.viewed["after"][req.After] {
				http.Error(w, "请先核对两侧预览", http.StatusBadRequest)
				return
			}
			if _, used := next[req.Before]; used {
				http.Error(w, "旧版区域已有配对，请先解除", http.StatusBadRequest)
				return
			}
			next[req.Before] = req.After
		case "remove":
			if req.After == "" || next[req.Before] != req.After {
				http.Error(w, "原配对已变化，请刷新", http.StatusConflict)
				return
			}
			delete(next, req.Before)
		case "reset":
			next = maps.Clone(p.catalog.Original)
		}
		if err := p.catalog.Validate(next); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		p.pairs = next
		p.state.Result, p.state.Error, p.state.OpenWarning = nil, "", ""
	case "run":
		out := p.state.Paths["output"]
		if out == "" {
			http.Error(w, "请选择新报告保存目录", http.StatusBadRequest)
			return
		}
		opts, err := p.catalog.ReplayOptions(out, p.pairs)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		opts.Folder, err = p.runFolder(req.RunName)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		p.autoOpen = req.AutoOpen
		p.start(opts)
	case "cancel":
		if p.cancel != nil {
			p.cancel()
		}
	default:
		http.NotFound(w, r)
		return
	}
	state := pairingState{taskState: p.state, Catalog: p.catalog, Pairs: p.pairs, Revision: p.revision,
		Dirty: p.catalog != nil && !maps.Equal(p.pairs, p.catalog.Original), AutoFillWarning: p.autoFillWarning}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(state)
}

// autofill reuses the most recently completed report as the pairing source
// exactly once, only while no source has been selected. It validates the
// report identity (when one exists) and then reopens the task directory with
// the same read-only checks as a manual selection, so a replaced, renamed or
// otherwise invalidated task stops here with a prompt instead of being opened.
func (p *pairing) autofill() {
	if p.catalog != nil || p.current == nil {
		return
	}
	report := p.current.get()
	if report == nil || report.Report == "" {
		return
	}
	if report.identity != nil {
		if err := report.identity.Check(report.Report); err != nil {
			p.autoFillWarning = "当前报告任务已失效或目录被替换，请重新选择原任务目录。"
			return
		}
	}
	dir := filepath.Dir(report.Report)
	catalog, err := comparison.OpenPairSource(dir)
	if err != nil {
		p.autoFillWarning = "当前报告任务无法读取，请重新选择原任务目录。"
		return
	}
	p.catalog = catalog
	p.revision++
	p.pairs = maps.Clone(catalog.Original)
	p.viewed = map[string]map[string]bool{"before": {}, "after": {}}
	p.state.Paths["source"] = dir
	p.state.Result, p.state.Error, p.state.OpenWarning = nil, "", ""
	p.autoFillWarning = ""
}

func (p *pairing) preview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	side := r.PathValue("side")
	i, err := strconv.Atoi(r.PathValue("index"))
	revision, revErr := strconv.ParseUint(r.URL.Query().Get("revision"), 10, 64)
	p.mu.Lock()
	source := p.catalog
	valid := !p.closing && source != nil && err == nil && revErr == nil && revision == p.revision && i >= 0 && i < len(source.Items[side])
	p.mu.Unlock()
	if !valid {
		http.Error(w, "无效或过期的预览区域", http.StatusBadRequest)
		return
	}

	// Keep one full-size working canvas in memory while previews are changing.
	select {
	case p.previewSlot <- struct{}{}:
		defer func() { <-p.previewSlot }()
	case <-r.Context().Done():
		return
	}
	im, partial, err := source.Preview(r.Context(), side, i)
	if err != nil {
		http.Error(w, "分块缺失、损坏或原任务已变化，请重新选择", http.StatusBadRequest)
		return
	}
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if encoder.Encode(&buf, im) != nil {
		http.Error(w, "预览生成失败", http.StatusInternalServerError)
		return
	}
	p.mu.Lock()
	if p.catalog != source || p.closing {
		p.mu.Unlock()
		http.Error(w, "原任务已切换", http.StatusConflict)
		return
	}
	p.viewed[side][source.Items[side][i].ID] = true
	p.mu.Unlock()
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Preview-Partial", strconv.FormatBool(partial))
	_, _ = w.Write(buf.Bytes())
}
