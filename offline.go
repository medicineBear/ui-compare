package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"ui-compare/internal/comparison"
)

type taskState struct {
	Paths     map[string]string   `json:"paths"`
	Mode      string              `json:"mode"`
	Threshold int                 `json:"threshold"`
	DPI       int                 `json:"dpi"`
	Missing   bool                `json:"missing"`
	Running   bool                `json:"running"`
	Progress  comparison.Progress `json:"progress"`
	Error     string              `json:"error,omitempty"`
	Result    *summary            `json:"result,omitempty"`
	outputState
}

type outputState struct {
	OutputWarning string `json:"outputWarning,omitempty"`
	OpenWarning   string `json:"openWarning,omitempty"`
}

type summary struct {
	identity         *comparison.ReportIdentity
	Status           string `json:"status"`
	ComparisonStatus string `json:"comparisonStatus"`
	Verdict          string `json:"verdict"`
	Report           string `json:"report"`
	Regions          int    `json:"regions"`
	Comparable       int    `json:"comparable"`
	Changed          int    `json:"changed"`
}

// Input paths only enter through native dialogs. Capture and pairing may
// also reuse the previously selected parent or the default Reports directory.
// The WebView cannot request arbitrary reads, writes or file launches.
type offline struct {
	mu       sync.Mutex
	state    taskState
	picking  bool
	pickMode string
	closing  bool
	cancel   context.CancelFunc
	done     chan struct{}
	pick     func(string) (string, error)
	open     func(string) error
	folders  *reportFolders
	location *comparison.OutputLocation
	autoOpen bool
	current  *currentReport
}

var pickTitles = map[string]string{"before": "选择已脱敏的旧版 PNG", "after": "选择已脱敏的新版 PNG", "source": "选择含 before 和 after 的原任务目录", "output": "选择报告保存目录"}

type pickSpec struct {
	Title         string
	Dir           bool
	FilterLabel   string
	FilterPattern string
}

// pickSpecFor keeps native dialog titles and filters tied to the selected
// mode. Images and replay keep their PNG and directory pickers; PDF mode only
// changes the two side pickers and leaves output as a directory.
func pickSpecFor(mode, field string) pickSpec {
	switch field {
	case "output":
		return pickSpec{Title: pickTitles["output"], Dir: true}
	case "source":
		return pickSpec{Title: pickTitles["source"], Dir: true}
	case "before", "after":
		if mode == "pdf" {
			title := "选择旧版 PDF"
			if field == "after" {
				title = "选择新版 PDF"
			}
			return pickSpec{Title: title, FilterLabel: "PDF", FilterPattern: "*.pdf"}
		}
		return pickSpec{Title: pickTitles[field], FilterLabel: "PNG", FilterPattern: "*.png"}
	case "scene":
		return pickSpec{Title: "选择场景配置文件", FilterLabel: "JSON", FilterPattern: "*.json"}
	}
	return pickSpec{}
}

// currentReport is the most recently completed report across the offline,
// live capture and manual pairing tasks. The retained summary keeps the report
// identity so a later pairing open can validate the task directory before
// reusing it; nothing else is shared or persisted.
type currentReport struct {
	mu     sync.Mutex
	report *summary
}

func (c *currentReport) set(s *summary) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.report = s
	c.mu.Unlock()
}

func (c *currentReport) get() *summary {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.report
}

func newOffline() *offline {
	o := &offline{
		state: taskState{Paths: map[string]string{}, Mode: "images", Threshold: 12, DPI: 144},
		open:  func(path string) error { return application.Get().Browser.OpenFile(path) },
	}
	o.pick = func(field string) (string, error) {
		mode := o.pickMode
		if mode == "" {
			mode = o.state.Mode
		}
		spec := pickSpecFor(mode, field)
		dialog := application.Get().Dialog.OpenFile().SetTitle(spec.Title).
			CanChooseFiles(!spec.Dir).CanChooseDirectories(spec.Dir).CanCreateDirectories(field == "output")
		if spec.FilterLabel != "" {
			dialog.AddFilter(spec.FilterLabel, spec.FilterPattern)
		} else if o.folders != nil {
			if path := o.state.Paths["output"]; path != "" {
				if info, err := os.Lstat(path); err == nil && info.IsDir() {
					dialog.SetDirectory(path)
				}
			}
		}
		return dialog.PromptForSingleSelection()
	}
	return o
}

func newReportTask(folders *reportFolders) *offline {
	o := newOffline()
	o.folders = folders
	o.refreshOutput()
	return o
}

func (o *offline) shutdown() {
	o.mu.Lock()
	o.closing = true
	if o.cancel != nil {
		o.cancel()
	}
	done := o.done
	o.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (o *offline) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/offline", o.serve)
	mux.HandleFunc("POST /api/offline/{action}", o.serve)
}

func (o *offline) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closing || o.picking {
		http.Error(w, "窗口正忙", http.StatusConflict)
		return
	}
	q := r.URL.Query()
	switch r.PathValue("action") {
	case "":
	case "pick":
		field := q.Get("field")
		if pickTitles[field] == "" || o.state.Running {
			http.Error(w, "无法选择文件", http.StatusBadRequest)
			return
		}
		o.pickMode = q.Get("mode")
		if o.pickMode == "" {
			o.pickMode = o.state.Mode
		}
		o.picking = true
		o.mu.Unlock()
		path, err := o.pick(field)
		o.mu.Lock()
		o.picking = false
		o.pickMode = ""
		if err != nil {
			http.Error(w, "无法打开系统选择窗口", http.StatusInternalServerError)
			return
		}
		if path != "" {
			o.state.Paths[field] = path
			o.state.Result = nil
			o.state.Error = ""
		}
	case "run":
		if o.state.Running {
			http.Error(w, "已有任务正在运行", http.StatusConflict)
			return
		}
		threshold, err := strconv.Atoi(q.Get("threshold"))
		mode := q.Get("mode")
		paths := o.state.Paths
		dpi := 144
		if raw := q.Get("dpi"); raw != "" {
			parsed, dpiErr := strconv.Atoi(raw)
			if dpiErr != nil || parsed < 20 || parsed > 600 {
				http.Error(w, "请检查文件、输出目录、阈值和 DPI", http.StatusBadRequest)
				return
			}
			dpi = parsed
		}
		valid := mode == "demo" || (mode == "replay" && paths["source"] != "") ||
			(mode == "images" && paths["before"] != "" && paths["after"] != "") ||
			(mode == "pdf" && paths["before"] != "" && paths["after"] != "")
		if !valid || paths["output"] == "" || err != nil || threshold < 0 || threshold > 255 {
			http.Error(w, "请检查文件、输出目录、阈值和 DPI", http.StatusBadRequest)
			return
		}
		o.start(comparison.Options{Mode: mode, Threshold: threshold, DPI: dpi, Missing: mode == "demo" && q.Get("missing") == "true",
			Source: paths["source"], Output: paths["output"], Before: paths["before"], After: paths["after"]})
	case "cancel":
		if o.cancel != nil {
			o.cancel()
		}
	case "open":
		if o.state.Result == nil || o.state.Error != "" {
			http.Error(w, "没有可打开的报告", http.StatusBadRequest)
			return
		}
		path := o.state.Result.Report
		o.mu.Unlock()
		err := o.open(path)
		o.mu.Lock()
		if err != nil {
			http.Error(w, "请从保存目录手动打开报告", http.StatusInternalServerError)
			return
		}
	default:
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(o.state)
}

func (o *offline) start(opts comparison.Options) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	o.cancel, o.done = cancel, done
	dpi := opts.DPI
	if dpi == 0 {
		dpi = 144
	}
	o.state = taskState{Paths: o.state.Paths, Mode: opts.Mode, Threshold: opts.Threshold, DPI: dpi, Missing: opts.Missing, Running: true,
		outputState: outputState{OutputWarning: o.state.OutputWarning}}
	go func() {
		defer close(done)
		defer cancel()
		r, err := comparison.Run(ctx, opts, func(p comparison.Progress) {
			o.mu.Lock()
			o.state.Progress = p
			o.mu.Unlock()
		})
		o.mu.Lock()
		defer o.mu.Unlock()
		o.cancel = nil
		o.state.Running = false
		if err != nil {
			o.state.Error = err.Error()
			return
		}
		o.finishReport(r)
	}()
}

func summarize(r *comparison.Result) *summary {
	result := &summary{identity: r.ReportIdentity, Status: r.Status, ComparisonStatus: r.ComparisonStatus, Verdict: r.Verdict,
		Report: filepath.Join(r.Dir, "report.html"), Regions: len(r.Regions)}
	for _, row := range r.Regions {
		result.Comparable += row.Comparable
		if row.Changed != nil {
			result.Changed += *row.Changed
		}
	}
	return result
}
